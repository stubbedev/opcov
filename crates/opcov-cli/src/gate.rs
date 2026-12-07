use std::cmp::Reverse;
use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::fs;
use std::io::{self, Write};
use std::mem;
use std::path::{Path, PathBuf};

use opcov_core::cfg::{Line, LoopShape, OpIndex};
use opcov_core::filter::{
    CaseSensitivity, CompiledFile, Decision, PatternMatch, Selection, SkipReason,
    UnresolvedSelection,
};
use opcov_core::kind::EdgeKind;
use opcov_core::kind::LoopKind;
use opcov_core::report::{
    FileCoverage, Function, Header, HitSet, Identified, Loop, LoopId, Outcome, OutcomeId, Settings,
    SourcePath, Span as ReportSpan, TestTable,
};
use opcov_php::{Check, Iteration, Unproven};
use opcov_syntax::{
    ClassName, Construct, ConstructKind, EnumCases, FunctionSource, Matching, OutcomeRef, Returned,
    SourceFile, Span, StrayMarker,
};
use serde::{Serialize, Serializer};

use crate::changes::{Change, ChangeSet, FileChange, resolve};
use crate::failure::{Failure, Verdict};
use crate::iterables::{self, Typed};
use crate::source;
use crate::stream;
use crate::view::is_nested;

pub(crate) const PHP_EXTENSION: &str = "php";

#[derive(Debug, Serialize)]
pub(crate) struct OutcomeFinding {
    id: OutcomeId,
    kind: EdgeKind,
    line: Line,
    span: Option<ReportSpan>,
}

impl OutcomeFinding {
    fn of(outcome: &Outcome) -> Self {
        return Self {
            id: outcome.id(),
            kind: outcome.kind().get(),
            line: outcome.line(),
            span: outcome.span(),
        };
    }

    fn location(&self) -> String {
        return self.span.map_or_else(
            || return format!("line {}", self.line),
            |span| return span.to_string(),
        );
    }
}

#[derive(Debug, Serialize)]
pub(crate) struct ExhaustiveMatch {
    #[serde(flatten)]
    outcome: OutcomeFinding,
    #[serde(rename = "enum")]
    enumeration: ClassName,
}

#[derive(Debug, Serialize)]
pub(crate) struct LoopFinding {
    id: LoopId,
    kind: LoopShape,
    line: Line,
}

#[derive(Debug, Serialize)]
#[serde(tag = "by", rename_all = "snake_case")]
pub(crate) enum NonEmpty {
    Marker { reason: String },
    Type { r#type: String },
    Returns { methods: Vec<String> },
    Chunk { method: String },
    Bounds { first: Check },
    Guarded { reason: String },
}

impl fmt::Display for NonEmpty {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Marker { reason } => write!(formatter, "marked non-empty: {reason}"),
            Self::Type { r#type } => write!(formatter, "it iterates {type}"),
            Self::Returns { methods } => write!(
                formatter,
                "every return of {} is non-empty",
                methods.join(", ")
            ),
            Self::Chunk { method } => write!(
                formatter,
                "{method} calls its callback only with a non-empty chunk"
            ),
            Self::Bounds { first } => write!(formatter, "its bounds are constant: {first}"),
            Self::Guarded { reason } => write!(formatter, "{reason}"),
        };
    }
}

#[derive(Debug, Serialize)]
pub(crate) struct NeverZero {
    #[serde(flatten)]
    looped: LoopFinding,
    #[serde(skip_serializing_if = "Option::is_none")]
    unproven: Option<Unproven>,
}

#[derive(Debug, Serialize)]
pub(crate) struct NonEmptyLoop {
    #[serde(flatten)]
    looped: LoopFinding,
    because: NonEmpty,
}

#[derive(Debug, Serialize)]
pub(crate) struct LineTests<'r> {
    line: Line,
    tests: Vec<&'r str>,
}

#[derive(Debug, Serialize)]
pub(crate) struct FunctionResult<'r> {
    key: String,
    span: Span,
    in_report: bool,
    uncovered_lines: Vec<Line>,
    unseen_outcomes: Vec<OutcomeFinding>,
    exhaustive_matches: Vec<ExhaustiveMatch>,
    loops_never_zero: Vec<NeverZero>,
    loops_non_empty: Vec<NonEmptyLoop>,
    loops_never_twice: Vec<LoopFinding>,
    stray_markers: Vec<StrayMarker>,
    lines: Vec<LineTests<'r>>,
}

impl FunctionResult<'_> {
    const fn findings(&self) -> usize {
        return self
            .uncovered_lines
            .len()
            .saturating_add(self.unseen_outcomes.len())
            .saturating_add(self.loops_never_zero.len())
            .saturating_add(self.loops_never_twice.len())
            .saturating_add(self.stray_markers.len());
    }
}

#[derive(Debug, Serialize)]
pub(crate) struct FileResult<'r> {
    path: SourcePath,
    functions: Vec<FunctionResult<'r>>,
}

type AnsweredEnums = BTreeMap<u32, Option<(String, Vec<String>)>>;
type MatchAnswer = (
    u32,
    EnumCases,
    Option<(ClassName, Box<[u8]>)>,
    Option<Returned>,
);

const fn only_declaration<T>(declarations: Option<&[T]>) -> Option<&T> {
    return match declarations {
        Some([only]) => Some(only),
        _ => None,
    };
}

#[derive(Debug, Default)]
struct Enums(BTreeMap<ClassName, Vec<EnumCases>>);

impl Enums {
    fn add(&mut self, declarations: impl IntoIterator<Item = EnumCases>) {
        for declaration in declarations {
            self.0
                .entry(declaration.name().clone())
                .or_default()
                .push(declaration);
        }
    }

    fn exhaustive(
        &self,
        candidate: &EnumCandidate,
        returns: &Returns,
        answered: Option<&AnsweredEnums>,
        cases: &BTreeMap<String, Vec<String>>,
    ) -> bool {
        let subject = candidate
            .returned
            .as_ref()
            .is_none_or(|returned| return returns.only(returned) == Some(candidate.arms.name()));
        if !subject {
            return false;
        }
        if let Some(declaration) = self.only(candidate.arms.name()) {
            return candidate.arms.covers(declaration);
        }
        if candidate.pending.is_some()
            && let Some(Some((declared, declared_cases))) =
                answered.and_then(|answered| return answered.get(&candidate.offset))
            && candidate
                .arms
                .name()
                .to_string()
                .eq_ignore_ascii_case(declared)
        {
            return covered(&candidate.arms, declared_cases);
        }
        let name = candidate.arms.name().to_string().to_ascii_lowercase();
        return cases
            .get(&name)
            .is_some_and(|declared| return covered(&candidate.arms, declared));
    }

    fn only(&self, name: &ClassName) -> Option<&EnumCases> {
        return only_declaration(self.0.get(name).map(Vec::as_slice));
    }
}

#[derive(Debug, Default)]
struct Returns(BTreeMap<Returned, Vec<ClassName>>);

impl Returns {
    fn add(&mut self, declarations: impl IntoIterator<Item = (Returned, ClassName)>) {
        for (returned, class) in declarations {
            self.0.entry(returned).or_default().push(class);
        }
    }

    fn only(&self, returned: &Returned) -> Option<&ClassName> {
        return only_declaration(self.0.get(returned).map(Vec::as_slice));
    }
}

#[derive(Debug)]
struct EnumCandidate {
    finding: OutcomeFinding,
    offset: u32,
    arms: EnumCases,
    pending: Option<(ClassName, Box<[u8]>)>,
    returned: Option<Returned>,
}

#[derive(Debug)]
struct AnalysedCandidate {
    finding: LoopFinding,
    offset: u32,
}

#[derive(Debug)]
struct Evaluated<'r> {
    result: FunctionResult<'r>,
    candidates: Vec<EnumCandidate>,
    analysed: Vec<AnalysedCandidate>,
}

impl<'r> Evaluated<'r> {
    fn finish(
        self,
        enums: &Enums,
        returns: &Returns,
        typed: Option<&BTreeMap<u32, Iteration>>,
        answered: Option<&AnsweredEnums>,
        cases: &BTreeMap<String, Vec<String>>,
    ) -> FunctionResult<'r> {
        let Self {
            mut result,
            candidates,
            analysed,
        } = self;
        for candidate in analysed {
            let because = match typed.and_then(|typed| return typed.get(&candidate.offset)) {
                Some(Iteration::NonEmpty { r#type }) => NonEmpty::Type {
                    r#type: r#type.clone(),
                },
                Some(Iteration::Returned { methods }) => NonEmpty::Returns {
                    methods: methods.clone(),
                },
                Some(Iteration::Chunked { method }) => NonEmpty::Chunk {
                    method: method.clone(),
                },
                Some(Iteration::Entered { first }) => NonEmpty::Bounds { first: *first },
                Some(Iteration::Guarded { reason }) => NonEmpty::Guarded {
                    reason: reason.clone(),
                },
                Some(Iteration::MaybeEmpty { unproven, .. }) => {
                    result.loops_never_zero.push(NeverZero {
                        looped: candidate.finding,
                        unproven: unproven.clone(),
                    });
                    continue;
                }
                Some(Iteration::MaybeSkipped) | None => {
                    result.loops_never_zero.push(NeverZero {
                        looped: candidate.finding,
                        unproven: None,
                    });
                    continue;
                }
            };
            result.loops_non_empty.push(NonEmptyLoop {
                looped: candidate.finding,
                because,
            });
        }
        result
            .loops_never_zero
            .sort_by_key(|never| return never.looped.id);
        result
            .loops_non_empty
            .sort_by_key(|known| return known.looped.id);
        for candidate in candidates {
            if enums.exhaustive(&candidate, returns, answered, cases) {
                result.exhaustive_matches.push(ExhaustiveMatch {
                    enumeration: candidate.arms.name().clone(),
                    outcome: candidate.finding,
                });
            } else {
                result.unseen_outcomes.push(candidate.finding);
            }
        }
        result
            .unseen_outcomes
            .sort_by_key(|finding| return finding.id);
        return result;
    }
}

#[derive(Debug)]
struct EvaluatedFile<'r> {
    path: SourcePath,
    functions: Vec<Evaluated<'r>>,
    enums: Vec<EnumCases>,
    returns: Vec<(Returned, ClassName)>,
    pending: BTreeMap<u32, (String, String)>,
    cases: BTreeSet<String>,
}

impl<'r> EvaluatedFile<'r> {
    fn finish(self, enums: &Enums, returns: &Returns, typed: &Typed) -> FileResult<'r> {
        let iterations = typed.loops(&self.path);
        let answered = typed.enums(&self.path);
        let cases = typed.cases();
        return FileResult {
            functions: self
                .functions
                .into_iter()
                .map(|function| return function.finish(enums, returns, iterations, answered, cases))
                .collect(),
            path: self.path,
        };
    }

    fn analysed_offsets(&self) -> BTreeSet<u32> {
        return self
            .functions
            .iter()
            .flat_map(|function| return function.analysed.iter())
            .map(|candidate| return candidate.offset)
            .collect();
    }

    fn unresolved(&self, enums: &Enums, returns: &Returns) -> impl Iterator<Item = Vec<u8>> {
        return self
            .functions
            .iter()
            .flat_map(|function| return function.candidates.iter())
            .flat_map(|candidate| {
                let enumeration =
                    Some(candidate.arms.name()).filter(|name| return !enums.0.contains_key(*name));
                let returned = candidate
                    .returned
                    .as_ref()
                    .filter(|returned| return !returns.0.contains_key(*returned))
                    .map(Returned::class);
                return enumeration.into_iter().chain(returned);
            })
            .map(|name| return name.short_key().to_vec());
    }
}

fn stem_key(path: &SourcePath) -> Option<Vec<u8>> {
    let stem = Path::new(path.as_str()).file_stem()?.to_str()?;
    return Some(stem.to_ascii_lowercase().into_bytes());
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "snake_case")]
enum ChangedLines {
    WholeFile,
    Parts {
        lines: Vec<Line>,
        removed_before: Vec<Line>,
    },
}

impl ChangedLines {
    fn of(changes: &[&FileChange]) -> Self {
        let mut lines = BTreeSet::new();
        let mut removed_before = BTreeSet::new();
        for change in changes {
            let FileChange::Parts(parts) = change else {
                return Self::WholeFile;
            };
            for part in parts {
                match *part {
                    Change::Lines(range) => lines.extend(range.lines()),
                    Change::Deletion { before, .. } => {
                        removed_before.insert(before);
                    }
                }
            }
        }
        return Self::Parts {
            lines: lines.into_iter().collect(),
            removed_before: removed_before.into_iter().collect(),
        };
    }
}

#[derive(Debug, Serialize)]
pub(crate) struct UnloadedFile {
    path: SourcePath,
    changed: ChangedLines,
}

#[derive(Debug)]
pub(crate) enum Unmeasurable {
    OutsideRoot,
    NotPhp,
    Missing,
    NotSelected(SkipReason),
    PatternNotEvaluated,
}

impl fmt::Display for Unmeasurable {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::OutsideRoot => formatter.write_str("outside the report's root"),
            Self::NotPhp => write!(formatter, "not a .{PHP_EXTENSION} file"),
            Self::Missing => formatter.write_str("does not exist"),
            Self::NotSelected(reason) => write!(formatter, "{reason}"),
            Self::PatternNotEvaluated => formatter.write_str(
                "the report's opcov.exclude_pattern may exclude it, and the gate cannot evaluate PCRE patterns",
            ),
        };
    }
}

impl Serialize for Unmeasurable {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        return serializer.collect_str(self);
    }
}

#[derive(Debug, Serialize)]
pub(crate) struct Unmeasured {
    path: String,
    reason: Unmeasurable,
}

#[derive(Debug, Serialize, Clone, Copy, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
enum VerdictName {
    Pass,
    Findings,
}

#[derive(Debug, Serialize)]
pub(crate) struct GateResult<'r> {
    verdict: VerdictName,
    findings: usize,
    files: Vec<FileResult<'r>>,
    unloaded: Vec<UnloadedFile>,
    unmeasured: Vec<Unmeasured>,
}

impl GateResult<'_> {
    pub(crate) const fn verdict(&self) -> Verdict {
        return match self.verdict {
            VerdictName::Pass => Verdict::Clean,
            VerdictName::Findings => Verdict::Findings,
        };
    }
}

const fn line_range(span: Span) -> (Line, Line) {
    return (span.start().line(), span.end().line());
}

fn innermost<'s>(functions: impl Iterator<Item = (usize, &'s FunctionSource)>) -> Option<usize> {
    return functions
        .max_by_key(|&(index, function)| {
            let span = function.span();
            return (span.start(), Reverse(span.end()), Reverse(index));
        })
        .map(|(index, _)| return index);
}

pub(crate) fn owner_of_line(functions: &[FunctionSource], line: Line) -> Option<usize> {
    return innermost(functions.iter().enumerate().filter(|(_, function)| {
        let (first, last) = line_range(function.span());
        return first <= line && line <= last;
    }));
}

fn owner_of_gap(functions: &[FunctionSource], before: Line) -> Option<usize> {
    return innermost(functions.iter().enumerate().filter(|(_, function)| {
        let (first, last) = line_range(function.span());
        return first < before && before <= last;
    }));
}

fn encloses(outer: Span, inner: Span) -> bool {
    return outer.start() <= inner.start() && inner.end() <= outer.end();
}

fn attribute_only(functions: &[FunctionSource], index: usize, line: Line) -> bool {
    return functions
        .get(index)
        .is_some_and(|function| return line < function.declaration());
}

fn selected_line(functions: &[FunctionSource], line: Line) -> Option<usize> {
    let index = owner_of_line(functions, line)?;
    return (!attribute_only(functions, index, line)).then_some(index);
}

fn selected_gap(
    functions: &[FunctionSource],
    before: Line,
    removed_attribute: bool,
) -> Option<usize> {
    let index = owner_of_gap(functions, before)?;
    let declaration = functions.get(index)?.declaration();
    let inside_attributes = removed_attribute && before <= declaration;
    return (!inside_attributes && !attribute_only(functions, index, before)).then_some(index);
}

pub(crate) fn changed_functions(
    functions: &[FunctionSource],
    change: &FileChange,
) -> BTreeSet<usize> {
    let FileChange::Parts(parts) = change else {
        return (0..functions.len()).collect();
    };
    let mut direct = BTreeSet::new();
    for part in parts {
        match *part {
            Change::Lines(range) => {
                direct.extend(
                    range
                        .lines()
                        .filter_map(|line| return selected_line(functions, line)),
                );
            }
            Change::Deletion {
                before,
                attribute_only,
            } => direct.extend(selected_gap(functions, before, attribute_only)),
        }
    }
    let mut selected = direct;
    for (index, function) in functions.iter().enumerate() {
        let mut current = (index, function);
        while is_nested(current.1.key()) {
            let Some(parent) = parent_of(functions, current.0) else {
                break;
            };
            if selected.contains(&parent) {
                selected.insert(index);
                break;
            }
            let Some(next) = functions.get(parent) else {
                break;
            };
            current = (parent, next);
        }
    }
    return selected;
}

fn parent_of(functions: &[FunctionSource], child: usize) -> Option<usize> {
    let span = functions.get(child)?.span();
    return innermost(functions.iter().enumerate().filter(|&(index, outer)| {
        return index != child && encloses(outer.span(), span);
    }));
}

pub(crate) fn test_names<'r>(tests: &'r TestTable, hits: &HitSet) -> Vec<&'r str> {
    return hits
        .as_slice()
        .iter()
        .filter_map(|index| return tests.name(*index))
        .collect();
}

fn covered(arms: &EnumCases, declared: &[String]) -> bool {
    return declared.iter().all(|declared| {
        return arms
            .cases()
            .iter()
            .any(|covered| return covered.eq_ignore_ascii_case(declared));
    });
}

fn enum_arms(
    function_source: &FunctionSource,
    matching: &Matching,
    outcome: &Outcome,
) -> Option<MatchAnswer> {
    let kind = outcome.kind().get();
    if kind != EdgeKind::MatchNoArm {
        return None;
    }
    let location = matching.location(outcome.site(), kind)?.ok()?;
    let construct = function_source.construct(&location)?;
    let offset = construct.offset();
    if let Some(arms) = construct.covers() {
        return Some((offset, arms.clone(), None, None));
    }
    if let Some((returned, arms)) = construct.returned() {
        return Some((offset, arms.clone(), None, Some(returned.clone())));
    }
    let (arms, class, property) = construct.pending_enum()?;
    return Some((
        offset,
        arms.clone(),
        Some((class.clone(), property.into())),
        None,
    ));
}

fn loop_construct<'s>(
    function_source: &'s FunctionSource,
    matching: &Matching,
    site: OpIndex,
) -> Option<&'s Construct> {
    let location = matching.location(site, EdgeKind::LoopBack)?.ok()?;
    return function_source.construct(&location);
}

#[derive(Debug, Default)]
struct Measured {
    unseen_outcomes: Vec<OutcomeFinding>,
    candidates: Vec<EnumCandidate>,
    loops_never_zero: Vec<NeverZero>,
    loops_non_empty: Vec<NonEmptyLoop>,
    analysed: Vec<AnalysedCandidate>,
    loops_never_twice: Vec<LoopFinding>,
}

fn never_zero(looped: &Loop) -> bool {
    return looped.zero().is_some_and(HitSet::is_empty);
}

#[expect(
    clippy::too_many_lines,
    reason = "one pass measures every outcome and loop the function holds"
)]
fn measure(
    function_source: &FunctionSource,
    function: &Function,
    within: impl Fn(Line) -> bool,
) -> Measured {
    let mut measured = Measured::default();
    let taken: BTreeSet<u32> = function
        .outcomes
        .as_slice()
        .iter()
        .filter(|outcome| return !outcome.hits().is_empty())
        .filter_map(|outcome| {
            return match outcome.kind().get() {
                EdgeKind::MatchArm(arm) => Some(arm),
                _ => None,
            };
        })
        .collect();
    let mut reported = BTreeSet::new();
    let unseen: Vec<&Outcome> = function
        .outcomes
        .as_slice()
        .iter()
        .filter(|outcome| {
            if let EdgeKind::MatchArm(arm) = outcome.kind().get()
                && (taken.contains(&arm) || !reported.insert(arm))
            {
                return false;
            }
            return outcome.hits().is_empty()
                && outcome.kind().get().counts_toward_verdict()
                && within(outcome.line());
        })
        .collect();
    let loops: Vec<&Loop> = function
        .loops
        .as_slice()
        .iter()
        .filter(|looped| return within(looped.line()))
        .collect();
    let needs_matching = unseen
        .iter()
        .any(|outcome| return outcome.kind().get() == EdgeKind::MatchNoArm)
        || loops.iter().any(|looped| return never_zero(looped));
    let matching = needs_matching.then(|| {
        let probes: Vec<OutcomeRef> = source::outcome_refs(function)
            .into_iter()
            .map(|(_, probe)| return probe)
            .collect();
        return function_source.match_outcomes(&probes);
    });
    for outcome in unseen {
        let finding = OutcomeFinding::of(outcome);
        match matching
            .as_ref()
            .and_then(|matching| return enum_arms(function_source, matching, outcome))
        {
            Some((offset, arms, pending, returned)) => measured.candidates.push(EnumCandidate {
                finding,
                offset,
                arms,
                pending,
                returned,
            }),
            None => measured.unseen_outcomes.push(finding),
        }
    }
    for looped in loops {
        let finding = || {
            return LoopFinding {
                id: looped.id(),
                kind: looped.kind().get(),
                line: looped.line(),
            };
        };
        if never_zero(looped) {
            let construct = matching.as_ref().and_then(|matching| {
                return loop_construct(function_source, matching, looped.site());
            });
            match construct {
                Some(construct) if let Some(reason) = construct.marker() => {
                    measured.loops_non_empty.push(NonEmptyLoop {
                        looped: finding(),
                        because: NonEmpty::Marker {
                            reason: reason.to_owned(),
                        },
                    });
                }
                Some(construct)
                    if matches!(
                        construct.kind(),
                        ConstructKind::Loop(LoopKind::Foreach | LoopKind::For)
                    ) =>
                {
                    measured.analysed.push(AnalysedCandidate {
                        finding: finding(),
                        offset: construct.offset(),
                    });
                }
                Some(_) | None => measured.loops_never_zero.push(NeverZero {
                    looped: finding(),
                    unproven: None,
                }),
            }
        }
        if looped.second().is_empty() {
            measured.loops_never_twice.push(finding());
        }
    }
    return measured;
}

fn evaluate_function<'r>(
    tests: &'r TestTable,
    file: &FileCoverage,
    source: &SourceFile,
    index: usize,
    measured: Option<&Function>,
) -> Option<Evaluated<'r>> {
    let functions = source.functions();
    let function_source = functions.get(index)?;
    let (first, last) = line_range(function_source.span());
    let within = |line: Line| return first <= line && line <= last;
    let mut uncovered_lines = Vec::new();
    let mut lines = Vec::new();
    for (line, hits) in file.lines.range(first..=last) {
        if owner_of_line(functions, *line) != Some(index) {
            continue;
        }
        if hits.is_empty() {
            uncovered_lines.push(*line);
        }
        lines.push(LineTests {
            line: *line,
            tests: test_names(tests, hits),
        });
    }
    let Measured {
        unseen_outcomes,
        candidates,
        loops_never_zero,
        loops_non_empty,
        analysed,
        loops_never_twice,
    } = measured.map_or_else(Measured::default, |function| {
        return measure(function_source, function, within);
    });
    return Some(Evaluated {
        result: FunctionResult {
            key: function_source.key().to_string(),
            span: function_source.span(),
            in_report: measured.is_some(),
            uncovered_lines,
            unseen_outcomes,
            exhaustive_matches: Vec::new(),
            loops_never_zero,
            loops_non_empty,
            loops_never_twice,
            stray_markers: source
                .stray_markers()
                .iter()
                .filter(|marker| return owner_of_line(functions, marker.line) == Some(index))
                .cloned()
                .collect(),
            lines,
        },
        candidates,
        analysed,
    });
}

fn evaluate_file<'r>(
    header: &'r Header,
    path: SourcePath,
    file: &FileCoverage,
    changes: &[&FileChange],
) -> Result<EvaluatedFile<'r>, Failure> {
    let source = source::load(&header.paths, &path, file)?;
    let functions = source.functions();
    let mut selected = BTreeSet::new();
    for change in changes {
        selected.extend(changed_functions(functions, change));
    }
    let results = selected
        .into_iter()
        .filter_map(|index| {
            let found = functions
                .get(index)
                .and_then(|function| return file.functions.get(function.key()));
            return evaluate_function(&header.tests, file, &source, index, found);
        })
        .collect();
    let pending = source
        .functions()
        .iter()
        .flat_map(|function| return function.constructs().iter())
        .filter_map(|construct| {
            let (arms, _, property) = construct.pending_enum()?;
            let property = String::from_utf8_lossy(property).into_owned();
            return Some((construct.offset(), (arms.name().to_string(), property)));
        })
        .collect();
    let cases = source
        .functions()
        .iter()
        .flat_map(|function| return function.constructs().iter())
        .filter_map(|construct| {
            let arms = construct
                .covers()
                .or_else(|| return construct.returned().map(|(_, arms)| return arms))
                .or_else(|| return construct.pending_enum().map(|(arms, _, _)| return arms))?;
            return Some(arms.name().to_string());
        })
        .collect();
    return Ok(EvaluatedFile {
        path,
        functions: results,
        enums: source.enums().to_vec(),
        returns: source.returns().to_vec(),
        pending,
        cases,
    });
}

pub(crate) fn selection(settings: &Settings, base: &Path) -> Result<Selection, Failure> {
    return UnresolvedSelection::from_entries(
        settings.collect_paths.iter().cloned(),
        settings.exclude_paths.iter().cloned(),
    )
    .resolve(
        |entry| return fs::canonicalize(base.join(entry)),
        CaseSensitivity::HOST,
    )
    .map_err(|error| {
        return Failure::failed(format!(
            "cannot rebuild the report's file selection relative to {}: {error}",
            base.display()
        ));
    });
}

pub(crate) fn unmeasurable(
    settings: &Settings,
    selection: &Selection,
    disk: &Path,
) -> Option<Unmeasurable> {
    return match selection.decide(CompiledFile::Resolved(disk), PatternMatch::Unmatched) {
        Decision::Skipped(reason) => Some(Unmeasurable::NotSelected(reason)),
        Decision::Selected if settings.exclude_pattern.is_some() => {
            Some(Unmeasurable::PatternNotEvaluated)
        }
        Decision::Selected => None,
    };
}

pub(crate) fn canonical(disk: &Path) -> Result<Option<PathBuf>, Failure> {
    return match fs::canonicalize(disk) {
        Ok(resolved) => Ok(Some(resolved)),
        Err(error) if error.kind() == io::ErrorKind::NotFound => Ok(None),
        Err(error) => Err(Failure::io("resolve", disk, &error)),
    };
}

fn split_unloaded<'c>(
    header: &Header,
    base: &Path,
    missing: impl Iterator<Item = (SourcePath, Vec<&'c FileChange>)>,
) -> Result<(Vec<UnloadedFile>, Vec<Unmeasured>), Failure> {
    let mut unmeasured = Vec::new();
    let mut candidates = Vec::new();
    for (path, changes) in missing {
        let is_php = Path::new(path.as_str())
            .extension()
            .is_some_and(|extension| return extension == PHP_EXTENSION);
        if !is_php {
            unmeasured.push(Unmeasured {
                path: path.to_string(),
                reason: Unmeasurable::NotPhp,
            });
            continue;
        }
        match canonical(&header.paths.disk_path(&path))? {
            Some(disk) => candidates.push((path, changes, disk)),
            None => unmeasured.push(Unmeasured {
                path: path.to_string(),
                reason: Unmeasurable::Missing,
            }),
        }
    }
    if candidates.is_empty() {
        return Ok((Vec::new(), unmeasured));
    }
    let selection = selection(&header.settings, base)?;
    let mut unloaded = Vec::new();
    for (path, changes, disk) in candidates {
        match unmeasurable(&header.settings, &selection, &disk) {
            Some(reason) => unmeasured.push(Unmeasured {
                path: path.to_string(),
                reason,
            }),
            None => unloaded.push(UnloadedFile {
                path,
                changed: ChangedLines::of(&changes),
            }),
        }
    }
    return Ok((unloaded, unmeasured));
}

pub(crate) fn evaluate<'r>(
    report: &Path,
    header: &'r Header,
    changes: &ChangeSet,
    base: &Path,
) -> Result<GateResult<'r>, Failure> {
    let mut targets: BTreeMap<SourcePath, Vec<&FileChange>> = BTreeMap::new();
    let mut outside = Vec::new();
    for (changed, change) in changes.files() {
        match resolve(&header.paths, base, changed) {
            Some(path) => targets.entry(path).or_default().push(change),
            None => outside.push(Unmeasured {
                path: changed.display().to_string(),
                reason: Unmeasurable::OutsideRoot,
            }),
        }
    }
    let mut evaluated = Vec::with_capacity(targets.len());
    stream::entries(
        report,
        header,
        &|path| return targets.contains_key(path),
        &|_, path, file| {
            let parts = targets.get(&path).map_or(&[][..], Vec::as_slice);
            return evaluate_file(header, path, &file, parts);
        },
        &mut |result| {
            evaluated.push(result);
            return Ok(());
        },
    )?;
    let mut enums = Enums::default();
    let mut returns = Returns::default();
    for file in &mut evaluated {
        enums.add(mem::take(&mut file.enums));
        returns.add(mem::take(&mut file.returns));
    }
    let wanted: BTreeSet<Vec<u8>> = evaluated
        .iter()
        .flat_map(|file| return file.unresolved(&enums, &returns))
        .collect();
    if !wanted.is_empty() {
        stream::entries(
            report,
            header,
            &|path| {
                return !targets.contains_key(path)
                    && stream::source_files(path)
                    && stem_key(path).is_some_and(|stem| return wanted.contains(&stem));
            },
            &|_, path, file| {
                return source::load(&header.paths, &path, &file).map(|declared| {
                    return (declared.enums().to_vec(), declared.returns().to_vec());
                });
            },
            &mut |(declared_enums, declared_returns)| {
                enums.add(declared_enums);
                returns.add(declared_returns);
                return Ok(());
            },
        )?;
    }
    let mut wanted = iterables::Wanted::default();
    for file in &evaluated {
        let offsets = file.analysed_offsets();
        if !offsets.is_empty() {
            wanted.loops.insert(file.path.clone(), offsets);
        }
        if !file.pending.is_empty() {
            wanted.enums.insert(file.path.clone(), file.pending.clone());
        }
        wanted.cases.extend(file.cases.iter().cloned());
    }
    let typed = iterables::resolve(&header.paths, base, wanted)?;
    let files: Vec<FileResult<'_>> = evaluated
        .into_iter()
        .map(|file| return file.finish(&enums, &returns, &typed))
        .collect();
    let measured: BTreeSet<&SourcePath> = files.iter().map(|file| return &file.path).collect();
    let missing = targets
        .into_iter()
        .filter(|(path, _)| return !measured.contains(path));
    let (unloaded, mut unmeasured) = split_unloaded(header, base, missing)?;
    unmeasured.extend(outside);
    let findings = files
        .iter()
        .flat_map(|file| return file.functions.iter())
        .fold(unloaded.len(), |total, function| {
            return total.saturating_add(function.findings());
        });
    let verdict = if findings == 0 {
        VerdictName::Pass
    } else {
        VerdictName::Findings
    };
    return Ok(GateResult {
        verdict,
        findings,
        files,
        unloaded,
        unmeasured,
    });
}

fn ranges(lines: &[Line]) -> String {
    let mut parts: Vec<String> = Vec::new();
    let mut run: Option<(Line, Line)> = None;
    for &line in lines {
        run = match run {
            Some((first, last)) if last.get().checked_add(1) == Some(line.get()) => {
                Some((first, line))
            }
            Some(previous) => {
                parts.push(render_run(previous));
                Some((line, line))
            }
            None => Some((line, line)),
        };
    }
    parts.extend(run.map(render_run));
    return parts.join(", ");
}

fn render_run((first, last): (Line, Line)) -> String {
    if first == last {
        return first.to_string();
    }
    return format!("{first}-{last}");
}

fn render_function(out: &mut dyn Write, function: &FunctionResult<'_>) -> io::Result<()> {
    let (first, last) = line_range(function.span);
    let lines = if first == last { "line" } else { "lines" };
    writeln!(
        out,
        "  {} ({lines} {})",
        function.key,
        render_run((first, last))
    )?;
    if !function.in_report {
        writeln!(out, "    not in the report: only its lines are checked")?;
    }
    if !function.uncovered_lines.is_empty() {
        writeln!(
            out,
            "    uncovered lines: {}",
            ranges(&function.uncovered_lines)
        )?;
    }
    for outcome in &function.unseen_outcomes {
        writeln!(
            out,
            "    unseen outcome {} {:?} at {}",
            outcome.id,
            outcome.kind,
            outcome.location()
        )?;
    }
    for exhaustive in &function.exhaustive_matches {
        writeln!(
            out,
            "    outcome {} {:?} at {} cannot be taken: the arms name every case of enum {}",
            exhaustive.outcome.id,
            exhaustive.outcome.kind,
            exhaustive.outcome.location(),
            exhaustive.enumeration
        )?;
    }
    for never in &function.loops_never_zero {
        let looped = &never.looped;
        write!(
            out,
            "    loop {} ({:?}, line {}) never ran zero times",
            looped.id, looped.kind, looped.line
        )?;
        match &never.unproven {
            Some(unproven) => writeln!(out, "; not proven non-empty: {unproven}")?,
            None => writeln!(out)?,
        }
    }
    for known in &function.loops_non_empty {
        writeln!(
            out,
            "    loop {} ({:?}, line {}) cannot run zero times: {}",
            known.looped.id, known.looped.kind, known.looped.line, known.because
        )?;
    }
    for looped in &function.loops_never_twice {
        writeln!(
            out,
            "    loop {} ({:?}, line {}) never ran two or more times",
            looped.id, looped.kind, looped.line
        )?;
    }
    for marker in &function.stray_markers {
        writeln!(
            out,
            "    opcov marker on line {}: {}",
            marker.line, marker.problem
        )?;
    }
    for line in function
        .lines
        .iter()
        .filter(|line| return !line.tests.is_empty())
    {
        writeln!(out, "    line {}: {}", line.line, line.tests.join(", "))?;
    }
    return Ok(());
}

fn render_unloaded(out: &mut dyn Write, changed: &ChangedLines) -> io::Result<()> {
    let ChangedLines::Parts {
        lines,
        removed_before,
    } = changed
    else {
        return writeln!(out, "  never loaded by any test: the whole file");
    };
    let mut parts = Vec::with_capacity(2);
    if !lines.is_empty() {
        parts.push(format!("changed lines {}", ranges(lines)));
    }
    if !removed_before.is_empty() {
        parts.push(format!("lines removed before {}", ranges(removed_before)));
    }
    return writeln!(out, "  never loaded by any test: {}", parts.join("; "));
}

pub(crate) fn render_text(out: &mut dyn Write, result: &GateResult<'_>) -> io::Result<()> {
    let mut checked = 0_usize;
    for file in &result.files {
        writeln!(out, "{}", file.path)?;
        for function in &file.functions {
            render_function(out, function)?;
            checked = checked.saturating_add(1);
        }
    }
    for file in &result.unloaded {
        writeln!(out, "{}", file.path)?;
        render_unloaded(out, &file.changed)?;
    }
    for unmeasured in &result.unmeasured {
        writeln!(
            out,
            "not in the report: {} ({})",
            unmeasured.path, unmeasured.reason
        )?;
    }
    if result.verdict == VerdictName::Pass {
        return writeln!(out, "gate: pass, {checked} changed function(s) checked");
    }
    write!(
        out,
        "gate: {} finding(s) in {checked} changed function(s)",
        result.findings
    )?;
    if !result.unloaded.is_empty() {
        write!(
            out,
            " and {} changed file(s) no test loaded",
            result.unloaded.len()
        )?;
    }
    return writeln!(out);
}

pub(crate) fn render_json(out: &mut dyn Write, result: &GateResult<'_>) -> io::Result<()> {
    serde_json::to_writer(&mut *out, result)?;
    return writeln!(out);
}
