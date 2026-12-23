use core::{num::NonZeroUsize, ops::Range};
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
    TooManySites,
    TooManyHits { path: FilePath },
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
            Self::TooManySites => f.write_str(
                "the measured files have more lines and branches than a report can number",
            ),
            Self::TooManyHits { path } => {
                write!(f, "{path} was hit by more tests than a report can count")
            }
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

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Cell(u32);

impl Cell {
    fn plus(self, offset: u32) -> Option<Self> {
        return self.0.checked_add(offset).map(Self);
    }
}

#[derive(Debug, Clone, Copy, Default)]
struct Hits<'a> {
    first: u32,
    start: u32,
    ends: &'a [u32],
    tests: &'a [TestIndex],
}

impl Hits<'_> {
    fn tests(self, cell: Option<Cell>) -> Result<HitSet, ModelError> {
        let found = cell.and_then(|cell| {
            let at = slot_of(cell.0.checked_sub(self.first)?);
            let end = *self.ends.get(at)?;
            let start = match at.checked_sub(1) {
                Some(before) => *self.ends.get(before)?,
                None => self.start,
            };
            return self.tests.get(slot_of(start)..slot_of(end));
        });
        return HitSet::new(found.unwrap_or_default().to_vec());
    }
}

#[derive(Debug, Clone, Copy)]
struct FileCells {
    first: Cell,
    lines: u32,
    end: Cell,
}

impl FileCells {
    fn line(self, line: Line) -> Option<Cell> {
        let offset = line.get().checked_sub(1)?;
        return (offset < self.lines)
            .then(|| return self.first.plus(offset))
            .flatten();
    }

    fn slots(self) -> Range<usize> {
        return slot_of(self.first.0)..slot_of(self.end.0);
    }
}

struct Cells {
    files: Vec<FileCells>,
    functions: Vec<Cell>,
}

impl Cells {
    fn of(records: Records<'_>) -> Option<Self> {
        let sites = |record: &FunctionRecord| {
            let loops = record.loops.len().checked_mul(2)?;
            return u32::try_from(record.outcomes.len().checked_add(loops)?).ok();
        };
        let mut within = vec![0_u32; records.files.len()];
        let mut functions = Vec::with_capacity(records.functions.len());
        for record in records.functions {
            let sites_before = within.get_mut(slot_of(record.file.0))?;
            functions.push(Cell(*sites_before));
            *sites_before = sites_before.checked_add(sites(record)?)?;
        }
        let mut next = Cell(0);
        let mut files = Vec::with_capacity(records.files.len());
        for (record, sites) in records.files.iter().zip(within) {
            let lines = record.lines.last().map_or(0, |line| return line.get());
            let first = next;
            next = first.plus(lines)?.plus(sites)?;
            files.push(FileCells {
                first,
                lines,
                end: next,
            });
        }
        for (cell, record) in functions.iter_mut().zip(records.functions) {
            let file = files.get(slot_of(record.file.0))?;
            *cell = file.first.plus(file.lines)?.plus(cell.0)?;
        }
        return Some(Self { files, functions });
    }

    fn file(&self, slot: usize) -> Option<FileCells> {
        return self.files.get(slot).copied();
    }

    fn function(&self, id: FunctionId) -> Option<Cell> {
        return self.functions.get(slot_of(id.0)).copied();
    }

    fn end(&self) -> usize {
        return self
            .files
            .last()
            .map_or(0, |file| return slot_of(file.end.0));
    }
}

fn loop_cells(function: Cell, record: &FunctionRecord, number: u32) -> Option<(Cell, Cell)> {
    let outcomes = u32::try_from(record.outcomes.len()).ok()?;
    let zero = function.plus(outcomes)?.plus(number.checked_mul(2)?)?;
    return Some((zero, zero.plus(1)?));
}

fn function_model(
    record: &FunctionRecord,
    cell: Option<Cell>,
    hits: Hits<'_>,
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
                hits.tests(cell.and_then(|cell| return cell.plus(number)))?,
            );
        })
        .collect::<Result<Vec<_>, ModelError>>()?;
    let loops = (0_u32..)
        .zip(&record.loops)
        .map(|(number, planned)| {
            let id = LoopId::new(number);
            let cells = cell.and_then(|cell| return loop_cells(cell, record, number));
            let zero = hits.tests(cells.map(|(zero, _)| return zero))?;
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
                hits.tests(cells.map(|(_, second)| return second))?,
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
    cells: Option<&'e Cells>,
    paths: Option<&'e RecordedPaths<'e>>,
}

pub(crate) fn unhit_entry(records: Records<'_>, record: &FileRecord) -> Result<Entry, ReportError> {
    let functions = FunctionModels {
        records,
        cells: None,
        paths: None,
    };
    return entry(functions, record, &record.path, Hits::default(), []);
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

fn entry(
    functions: FunctionModels<'_>,
    record: &FileRecord,
    key_file: &FilePath,
    hits: Hits<'_>,
    lines: impl IntoIterator<Item = (Line, HitSet)>,
) -> Result<Entry, ReportError> {
    let mut models = BTreeMap::new();
    for (key, &id) in &record.functions {
        let Some(function) = functions.records.function(id) else {
            continue;
        };
        let cell = functions.cells.and_then(|cells| return cells.function(id));
        let paths = match functions.paths {
            Some(paths) => paths.of_function(id, function)?,
            None => None,
        };
        models.insert(
            key.in_file(key_file),
            function_model(function, cell, hits, paths)?,
        );
    }
    return Ok(Entry {
        lines: line_hits(&record.lines, lines)?,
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

struct Tally<'e> {
    records: Records<'e>,
    cells: &'e Cells,
    tests: &'e Attribution<Covered>,
    order: Vec<(TestIndex, usize)>,
    counts: Vec<u32>,
}

impl<'e> Tally<'e> {
    fn of(
        records: Records<'e>,
        cells: &'e Cells,
        tests: &'e Attribution<Covered>,
        indexes: Vec<TestIndex>,
    ) -> Result<Self, ReportError> {
        let mut order: Vec<(TestIndex, usize)> = indexes.into_iter().zip(0..).collect();
        order.sort_unstable();
        let mut counts = vec![0_u32; cells.end()];
        let tally = Self {
            records,
            cells,
            tests,
            order,
            counts: Vec::new(),
        };
        for &(test, subject) in &tally.order {
            for covered in tests.items(subject) {
                match (tally.cell(covered), covered) {
                    (Some((_, Cell(cell))), _) => {
                        if let Some(count) = counts.get_mut(slot_of(cell)) {
                            *count = count.saturating_add(1);
                        }
                    }
                    (None, Covered::Line(_, line)) => {
                        return Err(ModelError::HitOnNonExecutableLine { line, test }.into());
                    }
                    (None, Covered::Outcome(..) | Covered::Zero(..) | Covered::Second(..)) => {}
                }
            }
        }
        return Ok(Self { counts, ..tally });
    }

    fn cell(&self, covered: Covered) -> Option<(usize, Cell)> {
        let (id, number) = match covered {
            Covered::Line(file, line) => {
                let slot = slot_of(file.0);
                return Some((slot, self.cells.file(slot)?.line(line)?));
            }
            Covered::Outcome(function, number)
            | Covered::Zero(function, number)
            | Covered::Second(function, number) => (function, number),
        };
        let record = self.records.function(id)?;
        let first = self.cells.function(id)?;
        let cell = match covered {
            Covered::Zero(..) => loop_cells(first, record, number)?.0,
            Covered::Second(..) => loop_cells(first, record, number)?.1,
            Covered::Line(..) | Covered::Outcome(..) => first.plus(number)?,
        };
        return Some((slot_of(record.file.0), cell));
    }

    fn total(&self, slot: usize) -> usize {
        return self
            .cells
            .file(slot)
            .and_then(|file| return self.counts.get(file.slots()))
            .unwrap_or_default()
            .iter()
            .fold(0, |total, &count| {
                return total.saturating_add(slot_of(count));
            });
    }

    fn place(&mut self, batch: &[Planned<'_>]) -> Result<Placed, ReportError> {
        let mut starts = vec![None; self.records.files.len()];
        let mut next = 0_u32;
        for planned in batch {
            let (Some(file), Some(start)) =
                (self.cells.file(planned.slot), starts.get_mut(planned.slot))
            else {
                continue;
            };
            *start = Some(next);
            for count in self.counts.get_mut(file.slots()).unwrap_or_default() {
                let cell = next;
                next = next.checked_add(*count).ok_or_else(|| {
                    return ReportError::TooManyHits {
                        path: planned.record.path.clone(),
                    };
                })?;
                *count = cell;
            }
        }
        let mut tests = vec![TestIndex::new(0); slot_of(next)];
        for &(test, subject) in &self.order {
            for covered in self.tests.items(subject) {
                let Some((slot, Cell(cell))) = self.cell(covered) else {
                    continue;
                };
                if starts.get(slot).copied().flatten().is_none() {
                    continue;
                }
                if let Some(next) = self.counts.get_mut(slot_of(cell))
                    && let Some(place) = tests.get_mut(slot_of(*next))
                {
                    *place = test;
                    *next = next.saturating_add(1);
                }
            }
        }
        return Ok(Placed { starts, tests });
    }
}

struct Placed {
    starts: Vec<Option<u32>>,
    tests: Vec<TestIndex>,
}

impl Placed {
    fn hits<'a>(&'a self, tally: &'a Tally<'_>, slot: usize) -> Hits<'a> {
        let found = tally.cells.file(slot).and_then(|file| {
            return Some(Hits {
                first: file.first.0,
                start: (*self.starts.get(slot)?)?,
                ends: tally.counts.get(file.slots())?,
                tests: &self.tests,
            });
        });
        return found.unwrap_or_default();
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
    fn weight(&self, tally: &Tally<'_>) -> usize {
        return tally
            .total(self.slot)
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
    hits: Hits<'_>,
) -> Result<EncodedEntry, ReportError> {
    let sha256 = digest(file)?;
    let cells = functions
        .cells
        .and_then(|cells| return cells.file(file.slot));
    let hit_lines = (1..=cells.map_or(0, |cells| return cells.lines))
        .filter_map(Line::new)
        .map(|line| {
            let cell = cells.and_then(|cells| return cells.line(line));
            return Ok((line, hits.tests(cell)?));
        })
        .filter(|found| return !matches!(found, Ok((_, tests)) if tests.is_empty()))
        .collect::<Result<Vec<_>, ModelError>>()?;
    let Entry { lines, functions } =
        entry(functions, file.record, &file.key_file, hits, hit_lines)?;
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
        tally: &Tally<'_>,
    ) -> Result<Vec<Planned<'e>>, ReportError> {
        let mut planned = Vec::new();
        for (slot, record) in self.files.records().files.iter().enumerate() {
            if !record.modelled() {
                continue;
            }
            let Some(content) = compiled(record)? else {
                if record.lines.is_empty() && tally.total(slot) == 0 {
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
        let subjects: Vec<&Subject> = tests.subjects().collect();
        let (table, indexes) = TestTable::from_unordered(&subjects)?;
        let index: BTreeMap<&Subject, TestIndex> =
            subjects.into_iter().zip(indexes.iter().copied()).collect();
        let recorded = RecordedPaths::of(&self.paths, |subject| return index.get(subject).copied());
        drop(index);
        let records = self.files.records();
        let cells = Cells::of(records).ok_or(ReportError::TooManySites)?;
        let mut tally = Tally::of(records, &cells, tests, indexes)?;
        let planned = self.plan(&paths, &tally)?;
        let header = Header {
            generator: generator()?,
            settings,
            paths,
            tests: table,
        };
        let mut writer = ReportWriter::begin(out, &header).map_err(ReportError::Io)?;
        let functions = FunctionModels {
            records,
            cells: Some(&cells),
            paths: Some(&recorded),
        };
        let weights: Vec<usize> = planned
            .iter()
            .map(|file| return file.weight(&tally))
            .collect();
        let mut rest = planned.as_slice();
        for length in batch_lengths(weights, BATCH_WEIGHT) {
            let (batch, remaining) = rest.split_at(length.min(rest.len()));
            rest = remaining;
            let placed = tally.place(batch)?;
            let encoder = writer.encoder();
            let entries = in_parallel(batch.iter().collect(), |file: &Planned<'_>| {
                return encode(encoder, functions, file, placed.hits(&tally, file.slot));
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
