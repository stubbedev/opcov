use core::num::NonZeroUsize;
use std::{
    collections::BTreeMap,
    ffi::CStr,
    fmt, fs,
    io::{self, Write},
    panic,
    path::Path,
    sync::{Mutex, PoisonError},
    thread,
};

use opcov_core::{
    cfg::{FilePath, FunctionKey, KeyError, Line},
    output::{AtomicWriteError, WriteFailure},
    report::{
        EncodedEntry, EntryEncoder, FileCoverage, Function, Generator, Header, HitSet, IdSorted,
        Loop, LoopId, MeasuredShape, ModelError, Outcome, OutcomeId, OutcomeKind, PathBase, Paths,
        ReportWriter, Sha256, SourcePath, Subject, TakenPath, TestIndex, TestTable, VmKind,
        WriteError, line_hits,
    },
};
use opcov_sys::{ZTS, opcov_php_version, zend_vm_kind};

use crate::{
    VERSION,
    engine::{
        Attribution, Content, Covered, Engine, FileRecord, Fingerprint, FunctionId, FunctionRecord,
        Records, Source, slot_of,
    },
    paths::{PathRecorder, Taken},
};

#[derive(Debug)]
pub(crate) enum ReportError {
    Model(ModelError),
    Key { path: SourcePath, error: KeyError },
    SourceChanged { path: FilePath },
    SourceUnreadable { path: FilePath, reason: String },
    SourceModified { path: FilePath },
    SourceUnknown { path: FilePath },
    VmKind(i32),
    PhpVersion,
    NotConfigured,
    LoopWithoutTest { function: FunctionKey, id: LoopId },
    TooManySites { function: FunctionKey },
    Io(io::Error),
}

impl fmt::Display for ReportError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Model(error) => write!(f, "{error}"),
            Self::Key { path, error } => {
                write!(f, "{path} cannot name the functions of its entry: {error}")
            }
            Self::SourceChanged { path } => write!(
                f,
                "{path} was compiled from different sources in this process, so no single sha256 describes its coverage"
            ),
            Self::SourceUnreadable { path, reason } => {
                write!(f, "the source of {path} could not be hashed: {reason}")
            }
            Self::SourceModified { path } => write!(
                f,
                "{path} changed on disk after PHP compiled it, so the sha256 of the compiled source cannot be computed; keep measured files unchanged until the report is written"
            ),
            Self::SourceUnknown { path } => {
                write!(f, "opcov recorded no source for the measured file {path}")
            }
            Self::VmKind(raw) => write!(f, "the Zend VM kind {raw} is unknown to opcov"),
            Self::PhpVersion => f.write_str("the PHP version is not valid UTF-8"),
            Self::NotConfigured => f.write_str("no file selection is configured for this request"),
            Self::LoopWithoutTest { function, id } => write!(
                f,
                "loop {id} of `{function}` has no planned test outcome to anchor its site"
            ),
            Self::TooManySites { function } => write!(
                f,
                "the file of `{function}` has more branches than a report can number"
            ),
            Self::Io(error) => write!(f, "{error}"),
        };
    }
}

impl From<ModelError> for ReportError {
    fn from(error: ModelError) -> Self {
        return Self::Model(error);
    }
}

pub(crate) struct Entry {
    pub(crate) lines: BTreeMap<Line, HitSet>,
    pub(crate) functions: BTreeMap<FunctionKey, Function>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Hits {
    lines: Vec<(Line, TestIndex)>,
    sites: Vec<(u32, TestIndex)>,
}

struct Sites(Vec<(u32, TestIndex)>);

impl Sites {
    fn new(mut hits: Vec<(u32, TestIndex)>) -> Self {
        hits.sort_unstable();
        return Self(hits);
    }

    fn tests(&self, site: u32) -> Result<HitSet, ModelError> {
        let first = self.0.partition_point(|hit| return hit.0 < site);
        return HitSet::new(
            self.0
                .get(first..)
                .unwrap_or_default()
                .iter()
                .take_while(|hit| return hit.0 == site)
                .map(|&(_, test)| return test)
                .collect(),
        );
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct SiteBase(u32);

impl SiteBase {
    fn width(record: &FunctionRecord) -> Option<u32> {
        let loops = record.loops.len().checked_mul(2)?;
        return u32::try_from(record.outcomes.len().checked_add(loops)?).ok();
    }

    const fn outcome(self, number: u32) -> u32 {
        return self.0.saturating_add(number);
    }

    fn loops(self, record: &FunctionRecord, number: u32) -> Self {
        let outcomes = u32::try_from(record.outcomes.len()).unwrap_or(u32::MAX);
        return Self(
            self.0
                .saturating_add(outcomes)
                .saturating_add(number.saturating_mul(2)),
        );
    }

    const fn zero(self) -> u32 {
        return self.0;
    }

    const fn second(self) -> u32 {
        return self.0.saturating_add(1);
    }
}

fn site_bases(records: Records<'_>) -> Result<Vec<SiteBase>, ReportError> {
    let mut next = vec![0_u32; records.files.len()];
    return records
        .functions
        .iter()
        .map(|record| {
            let too_many = || {
                return ReportError::TooManySites {
                    function: record.key.clone(),
                };
            };
            let next = next.get_mut(slot_of(record.file.0)).ok_or_else(too_many)?;
            let base = SiteBase(*next);
            *next = SiteBase::width(record)
                .and_then(|width| return next.checked_add(width))
                .ok_or_else(too_many)?;
            return Ok(base);
        })
        .collect();
}

fn function_model(
    record: &FunctionRecord,
    base: SiteBase,
    sites: &Sites,
    paths: Option<Paths>,
) -> Result<Function, ReportError> {
    let outcomes = (0_u32..)
        .zip(&record.outcomes)
        .map(|(number, outcome)| {
            return Outcome::new(
                OutcomeId::new(number),
                outcome.site,
                OutcomeKind::new(outcome.kind)?,
                outcome.line,
                None,
                sites.tests(base.outcome(number))?,
            );
        })
        .collect::<Result<Vec<_>, ModelError>>()?;
    let loops = (0_u32..)
        .zip(&record.loops)
        .map(|(number, planned)| {
            let id = LoopId::new(number);
            let at = base.loops(record, number);
            let zero = sites.tests(at.zero())?;
            return Ok(Loop::new(
                id,
                planned.site.ok_or_else(|| {
                    return ReportError::LoopWithoutTest {
                        function: record.key.clone(),
                        id,
                    };
                })?,
                MeasuredShape::new(planned.shape)?,
                planned.line,
                planned.zero_possible.then_some(zero),
                sites.tests(at.second())?,
            ));
        })
        .collect::<Result<Vec<_>, ReportError>>()?;
    return Ok(Function {
        span: None,
        outcomes: IdSorted::new(outcomes)?,
        loops: IdSorted::new(loops)?,
        paths,
    });
}

#[derive(Clone, Copy)]
pub(crate) struct FunctionModels<'e> {
    records: Records<'e>,
    bases: Option<&'e [SiteBase]>,
    paths: Option<&'e RecordedPaths<'e>>,
}

pub(crate) fn unhit_entry(records: Records<'_>, record: &FileRecord) -> Result<Entry, ReportError> {
    let functions = FunctionModels {
        records,
        bases: None,
        paths: None,
    };
    return entry(functions, record, &record.path, Hits::default());
}

pub(crate) struct RecordedPaths<'e> {
    recorder: &'e PathRecorder,
    taken: BTreeMap<Taken, Vec<TestIndex>>,
}

impl<'e> RecordedPaths<'e> {
    fn of(recorder: &'e PathRecorder, index: impl Fn(&Subject) -> Option<TestIndex>) -> Self {
        let mut taken: BTreeMap<Taken, Vec<TestIndex>> = BTreeMap::new();
        for (subject, paths) in recorder.subjects() {
            let Some(index) = index(subject) else {
                continue;
            };
            for path in paths {
                taken.entry(path).or_default().push(index);
            }
        }
        return Self { recorder, taken };
    }

    fn of_function(
        &self,
        id: FunctionId,
        record: &FunctionRecord,
    ) -> Result<Option<Paths>, ModelError> {
        let Some(planned) = &record.paths else {
            return Ok(None);
        };
        let mut taken = self
            .taken
            .range(Taken::of(id))
            .filter_map(|(&path, tests)| return Some((self.recorder.key(path)?, tests)))
            .map(|(key, tests)| {
                let mut tests = tests.clone();
                tests.sort_unstable();
                return Ok(TakenPath {
                    key,
                    hits: HitSet::new(tests)?,
                });
            })
            .collect::<Result<Vec<_>, ModelError>>()?;
        taken.sort_unstable_by(|left, right| return left.key.cmp(&right.key));
        let mut gaps = self.recorder.gaps(id);
        let graph = match planned {
            Ok(plan) => Some(plan.graph().clone()),
            Err(gap) => {
                gaps.insert(*gap);
                None
            }
        };
        return Paths::new(graph, taken, gaps).map(Some);
    }
}

pub(crate) fn entry(
    functions: FunctionModels<'_>,
    record: &FileRecord,
    key_file: &FilePath,
    hits: Hits,
) -> Result<Entry, ReportError> {
    let sites = Sites::new(hits.sites);
    let mut models = BTreeMap::new();
    for (key, &id) in &record.functions {
        let base = functions.bases.map_or(Some(SiteBase(0)), |bases| {
            return bases.get(slot_of(id.0)).copied();
        });
        let Some((function, base)) = functions.records.function(id).zip(base) else {
            continue;
        };
        let paths = match functions.paths {
            Some(paths) => paths.of_function(id, function)?,
            None => None,
        };
        models.insert(
            key.in_file(key_file),
            function_model(function, base, &sites, paths)?,
        );
    }
    return Ok(Entry {
        lines: line_hits(&record.lines, hits.lines)?,
        functions: models,
    });
}

fn vm_kind() -> Result<VmKind, ReportError> {
    // SAFETY: zend_vm_kind only returns a compile-time constant of the running engine.
    let raw = unsafe { zend_vm_kind() };
    let kind = opcov_sys::VmKind::try_from(raw)
        .map_err(|unknown| return ReportError::VmKind(unknown.0))?;
    return match kind.name().to_bytes() {
        b"CALL" => Ok(VmKind::Call),
        b"SWITCH" => Ok(VmKind::Switch),
        b"GOTO" => Ok(VmKind::Goto),
        b"HYBRID" => Ok(VmKind::Hybrid),
        b"TAILCALL" => Ok(VmKind::Tailcall),
        _ => Err(ReportError::VmKind(raw)),
    };
}

fn generator() -> Result<Generator, ReportError> {
    // SAFETY: php_version returns a static NUL-terminated string.
    let php = unsafe { CStr::from_ptr(opcov_php_version()) }
        .to_str()
        .map_err(|_utf8| return ReportError::PhpVersion)?;
    return Ok(Generator {
        opcov: VERSION.to_string_lossy().into_owned(),
        php: php.to_owned(),
        zts: ZTS,
        vm: vm_kind()?,
    });
}

fn compiled(record: &FileRecord) -> Result<Option<Content>, ReportError> {
    let path = || return record.path.clone();
    return match &record.source {
        Some(Source::Compiled(content)) => Ok(Some(*content)),
        Some(Source::Changed) => Err(ReportError::SourceChanged { path: path() }),
        Some(Source::Unreadable(reason)) => Err(ReportError::SourceUnreadable {
            path: path(),
            reason: reason.clone(),
        }),
        None => Ok(None),
    };
}

fn digest_file(path: &FilePath, compiled: Fingerprint) -> Result<Sha256, ReportError> {
    let content = fs::read(path.to_path_buf()).map_err(|error| {
        return ReportError::SourceUnreadable {
            path: path.clone(),
            reason: format!("cannot read it to write the report: {error}"),
        };
    })?;
    if Fingerprint::of(&content) != compiled {
        return Err(ReportError::SourceModified { path: path.clone() });
    }
    return Ok(Sha256::digest(&content));
}

fn digest(planned: &Planned<'_>) -> Result<Sha256, ReportError> {
    return match planned.content {
        Content::Text(sha256) => Ok(sha256),
        Content::File(fingerprint) => digest_file(&planned.record.path, fingerprint),
    };
}

fn in_parallel<T: Send, R: Send>(items: Vec<T>, work: impl Fn(T) -> R + Sync) -> Vec<R> {
    let workers = thread::available_parallelism()
        .map_or(1, NonZeroUsize::get)
        .min(items.len());
    let queue = Mutex::new(items.into_iter().enumerate());
    let next = || return queue.lock().unwrap_or_else(PoisonError::into_inner).next();
    let mut done = thread::scope(|scope| {
        let handles: Vec<_> = (0..workers)
            .map(|_| {
                return scope.spawn(|| {
                    return core::iter::from_fn(next)
                        .map(|(index, item)| return (index, work(item)))
                        .collect::<Vec<_>>();
                });
            })
            .collect();
        return handles
            .into_iter()
            .flat_map(|handle| {
                return handle
                    .join()
                    .unwrap_or_else(|payload| panic::resume_unwind(payload));
            })
            .collect::<Vec<_>>();
    });
    done.sort_unstable_by_key(|&(index, _)| return index);
    return done.into_iter().map(|(_, result)| return result).collect();
}

const BATCH_WEIGHT: usize = 1 << 23;

#[derive(Debug, Clone, Copy, Default)]
struct HitCount {
    lines: usize,
    sites: usize,
}

impl HitCount {
    const fn total(self) -> usize {
        return self.lines.saturating_add(self.sites);
    }
}

struct HitsByTest<'e> {
    records: Records<'e>,
    bases: &'e [SiteBase],
    tests: &'e Attribution<Covered>,
    indexes: &'e [TestIndex],
}

impl HitsByTest<'_> {
    fn each(&self, mut visit: impl FnMut(usize, Covered, TestIndex)) {
        for ((_, covered), &test) in self.tests.subjects().zip(self.indexes) {
            for covered in covered {
                let file = match covered {
                    Covered::Line(file, _) => Some(file),
                    Covered::Outcome(function, _)
                    | Covered::Zero(function, _)
                    | Covered::Second(function, _) => self
                        .records
                        .function(function)
                        .map(|record| return record.file),
                };
                if let Some(file) = file {
                    visit(slot_of(file.0), covered, test);
                }
            }
        }
    }

    fn counts(&self) -> Vec<HitCount> {
        let mut counts = vec![HitCount::default(); self.records.files.len()];
        self.each(|slot, covered, _| {
            if let Some(count) = counts.get_mut(slot) {
                let count = match covered {
                    Covered::Line(..) => &mut count.lines,
                    Covered::Outcome(..) | Covered::Zero(..) | Covered::Second(..) => {
                        &mut count.sites
                    }
                };
                *count = count.saturating_add(1);
            }
        });
        return counts;
    }

    fn site(&self, covered: Covered) -> Option<u32> {
        let (function, number) = match covered {
            Covered::Line(..) => return None,
            Covered::Outcome(function, number)
            | Covered::Zero(function, number)
            | Covered::Second(function, number) => (function, number),
        };
        let base = *self.bases.get(slot_of(function.0))?;
        let loops = || return Some(base.loops(self.records.function(function)?, number));
        return match covered {
            Covered::Line(..) => None,
            Covered::Outcome(..) => Some(base.outcome(number)),
            Covered::Zero(..) => loops().map(SiteBase::zero),
            Covered::Second(..) => loops().map(SiteBase::second),
        };
    }

    fn gather(&self, batch: &[Planned<'_>], counts: &[HitCount]) -> Vec<Hits> {
        let mut position = vec![None; self.records.files.len()];
        let mut gathered = Vec::with_capacity(batch.len());
        for (at, planned) in batch.iter().enumerate() {
            if let Some(marker) = position.get_mut(planned.slot) {
                *marker = Some(at);
            }
            let count = counts.get(planned.slot).copied().unwrap_or_default();
            gathered.push(Hits {
                lines: Vec::with_capacity(count.lines),
                sites: Vec::with_capacity(count.sites),
            });
        }
        self.each(|slot, covered, test| {
            let hits = position
                .get(slot)
                .copied()
                .flatten()
                .and_then(|at| return gathered.get_mut(at));
            let Some(hits) = hits else {
                return;
            };
            if let Covered::Line(_, line) = covered {
                hits.lines.push((line, test));
            } else if let Some(site) = self.site(covered) {
                hits.sites.push((site, test));
            }
        });
        return gathered;
    }
}

struct Planned<'e> {
    path: SourcePath,
    slot: usize,
    record: &'e FileRecord,
    key_file: FilePath,
    content: Content,
}

impl Planned<'_> {
    fn weight(&self, counts: &[HitCount]) -> usize {
        let hits = counts
            .get(self.slot)
            .map_or(0, |count| return count.total());
        return hits
            .saturating_add(self.record.lines.len())
            .saturating_add(self.record.functions.len());
    }
}

fn batch_lengths(sizes: impl IntoIterator<Item = usize>, budget: usize) -> Vec<usize> {
    let mut lengths = Vec::new();
    let mut length = 0_usize;
    let mut total = 0_usize;
    for size in sizes {
        if length > 0 && total.saturating_add(size) > budget {
            lengths.push(length);
            length = 0;
            total = 0;
        }
        length = length.saturating_add(1);
        total = total.saturating_add(size);
    }
    if length > 0 {
        lengths.push(length);
    }
    return lengths;
}

impl From<WriteError> for ReportError {
    fn from(error: WriteError) -> Self {
        return match error {
            WriteError::Model(error) => Self::Model(*error),
            WriteError::Io(error) => Self::Io(error),
        };
    }
}

pub(crate) fn write_failure(target: &Path, error: &AtomicWriteError<ReportError>) -> String {
    let action = match &error.failure {
        WriteFailure::Content(content) if !matches!(content, ReportError::Io(_)) => {
            "cannot build the report for"
        }
        WriteFailure::Content(_) | WriteFailure::NoFileName { .. } | WriteFailure::Io(_) => {
            "cannot write the report to"
        }
    };
    return format!("{action} {}: {error}", target.display());
}

fn encode(
    encoder: &EntryEncoder,
    functions: FunctionModels<'_>,
    file: &Planned<'_>,
    hits: Hits,
) -> Result<EncodedEntry, ReportError> {
    let sha256 = digest(file)?;
    let Entry { lines, functions } = entry(functions, file.record, &file.key_file, hits)?;
    let coverage = FileCoverage {
        sha256,
        lines,
        functions,
    };
    return Ok(encoder.encode(file.path.clone(), &coverage)?);
}

impl Engine {
    fn plan<'e>(
        &'e self,
        paths: &PathBase,
        counts: &[HitCount],
    ) -> Result<Vec<Planned<'e>>, ReportError> {
        let mut planned = Vec::new();
        for (slot, record) in self.files.records().files.iter().enumerate() {
            if !record.modelled() {
                continue;
            }
            let Some(content) = compiled(record)? else {
                let hit = counts
                    .get(slot)
                    .is_some_and(|count| return count.total() > 0);
                if record.lines.is_empty() && !hit {
                    continue;
                }
                return Err(ReportError::SourceUnknown {
                    path: record.path.clone(),
                });
            };
            let path = paths.locate(record.path.as_str())?;
            let key_file: FilePath = path.as_str().parse().map_err(|error| {
                return ReportError::Key {
                    path: path.clone(),
                    error,
                };
            })?;
            planned.push(Planned {
                path,
                slot,
                record,
                key_file,
                content,
            });
        }
        planned.sort_unstable_by(|left, right| return left.path.cmp(&right.path));
        return Ok(planned);
    }

    pub(crate) fn write_report<W: Write>(&self, paths: PathBase, out: W) -> Result<W, ReportError> {
        let settings = self
            .request
            .as_ref()
            .and_then(|request| return request.settings.clone())
            .ok_or(ReportError::NotConfigured)?;
        let tests = &self.attribution;
        let subjects: Vec<Subject> = tests
            .subjects()
            .map(|(subject, _)| return subject.clone())
            .collect();
        let (table, indexes) = TestTable::from_unordered(&subjects)?;
        let index: BTreeMap<&Subject, TestIndex> =
            subjects.iter().zip(indexes.iter().copied()).collect();
        let recorded = RecordedPaths::of(&self.paths, |subject| return index.get(subject).copied());
        drop(index);
        drop(subjects);
        let records = self.files.records();
        let bases = site_bases(records)?;
        let hits = HitsByTest {
            records,
            bases: &bases,
            tests,
            indexes: &indexes,
        };
        let counts = hits.counts();
        let planned = self.plan(&paths, &counts)?;
        let header = Header {
            generator: generator()?,
            settings,
            paths,
            tests: table,
        };
        let mut writer = ReportWriter::begin(out, &header).map_err(ReportError::Io)?;
        let functions = FunctionModels {
            records,
            bases: Some(&bases),
            paths: Some(&recorded),
        };
        let weights = planned.iter().map(|file| return file.weight(&counts));
        let mut rest = planned.as_slice();
        for length in batch_lengths(weights, BATCH_WEIGHT) {
            let (batch, remaining) = rest.split_at(length.min(rest.len()));
            rest = remaining;
            let work = batch.iter().zip(hits.gather(batch, &counts)).collect();
            let encoder = writer.encoder();
            let entries = in_parallel(work, |(file, hits)| {
                return encode(encoder, functions, file, hits);
            });
            for entry in entries {
                writer.append(entry?)?;
            }
        }
        return writer.finish().map_err(ReportError::Io);
    }
}

#[cfg(test)]
mod tests {
    use super::batch_lengths;

    #[test]
    fn batches_stay_within_the_budget_and_keep_every_file() {
        assert_eq!(
            batch_lengths([3, 3, 3, 3], 6),
            [2, 2],
            "two files fit each batch"
        );
        assert_eq!(
            batch_lengths([1, 2, 3], 6),
            [3],
            "everything fits one batch"
        );
        assert_eq!(batch_lengths([], 6), [0_usize; 0], "no files, no batches");
    }

    #[test]
    fn a_file_larger_than_the_budget_gets_a_batch_of_its_own() {
        assert_eq!(
            batch_lengths([1, 10, 1], 4),
            [1, 1, 1],
            "the large file stands alone"
        );
        assert_eq!(
            batch_lengths([0, 0, 9], 4),
            [2, 1],
            "empty files join the batch before"
        );
    }
}
