use std::borrow::Cow;
use std::cmp::Reverse;
use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::fs;
use std::io::{self, Write};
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
use opcov_php::{Always, Branch, Check, Iteration, Sites, Test};
use opcov_syntax::{
    BranchKind, Claim, Construct, ConstructKind, FunctionSource, Matching, OutcomeRef, SourceFile,
    Span, StrayMarker,
};
use serde::{Deserialize, Serialize};

use crate::changes::{Change, ChangeSet, FileChange, resolve};
use crate::failure::{Failure, Verdict};
use crate::outcomes::{self, Answered, Typed};
use crate::source;
use crate::stream;
use crate::view::is_nested;

pub(crate) const PHP_EXTENSION: &str = "php";

#[derive(Debug, Serialize, Deserialize)]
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

#[derive(Debug, Serialize, Deserialize)]
#[serde(tag = "by", rename_all = "snake_case")]
pub(crate) enum Proof {
    Type { r#type: String, is: Fact },
    Marker { reason: String },
}

impl fmt::Display for Proof {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Type { r#type, is } => formatter.write_str(&is.reason(r#type)),
            Self::Marker { reason } => write!(formatter, "marked impossible: {reason}"),
        };
    }
}

#[derive(Debug, Serialize, Deserialize)]
#[serde(tag = "by", rename_all = "snake_case")]
pub(crate) enum Ended {
    Type { r#type: String },
    Marker { reason: String },
}

impl fmt::Display for Ended {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Type { r#type } => write!(formatter, "the statement before it has type {type}"),
            Self::Marker { reason } => write!(formatter, "marked impossible: {reason}"),
        };
    }
}

#[derive(Debug, Clone, Copy, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum Fact {
    Exhaustive,
    Truthy,
    Falsy,
    NonNull,
    Null,
}

impl Fact {
    const fn of(always: Always) -> Self {
        return match always {
            Always::Truthy => Self::Truthy,
            Always::Falsy => Self::Falsy,
            Always::NonNull => Self::NonNull,
            Always::Null => Self::Null,
        };
    }

    fn reason(self, r#type: &str) -> String {
        return match self {
            Self::Exhaustive => format!("every value of its subject's type {type} has an arm"),
            Self::Truthy => format!("its operand has type {type}, which is always truthy"),
            Self::Falsy => format!("its operand has type {type}, which is always falsy"),
            Self::NonNull => format!("its operand has type {type}, which is never null"),
            Self::Null => format!("its operand has type {type}, which is always null"),
        };
    }
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct ImpossibleOutcome {
    #[serde(flatten)]
    outcome: OutcomeFinding,
    #[serde(flatten)]
    because: Proof,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct UnreachableLine {
    line: Line,
    #[serde(flatten)]
    because: Ended,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct LoopFinding {
    id: LoopId,
    kind: LoopShape,
    line: Line,
}

#[derive(Debug, Serialize, Deserialize)]
#[serde(tag = "by", rename_all = "snake_case")]
pub(crate) enum NonEmpty {
    Marker { reason: String },
    Type { r#type: String },
    Bounds { first: Check },
}

impl fmt::Display for NonEmpty {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Marker { reason } => write!(formatter, "marked non-empty: {reason}"),
            Self::Type { r#type } => write!(formatter, "it iterates {type}"),
            Self::Bounds { first } => write!(formatter, "its first check always holds: {first}"),
        };
    }
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct NeverZero {
    #[serde(flatten)]
    looped: LoopFinding,
    #[serde(skip_serializing_if = "Option::is_none")]
    iterates: Option<String>,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct NonEmptyLoop {
    #[serde(flatten)]
    looped: LoopFinding,
    because: NonEmpty,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct LineTests<'r> {
    line: Line,
    #[serde(borrow)]
    tests: Vec<Cow<'r, str>>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    outside: Vec<String>,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct OutcomeOutside {
    #[serde(flatten)]
    outcome: OutcomeFinding,
    outside: Vec<String>,
}

#[derive(Debug, Clone, Copy, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum Ran {
    Zero,
    Twice,
}

impl fmt::Display for Ran {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return formatter.write_str(match self {
            Self::Zero => "ran zero times",
            Self::Twice => "ran two or more times",
        });
    }
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct LoopOutside {
    #[serde(flatten)]
    looped: LoopFinding,
    ran: Ran,
    outside: Vec<String>,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct MarkerFinding {
    line: Line,
    problem: String,
}

impl MarkerFinding {
    fn stray(marker: &StrayMarker) -> Self {
        return Self {
            line: marker.line,
            problem: marker.problem.to_string(),
        };
    }

    fn redundant(line: Line, proven: impl fmt::Display) -> Self {
        return Self {
            line,
            problem: format!("the marker is redundant: {proven}"),
        };
    }

    fn stale(line: Line, happened: impl fmt::Display, tests: &[String]) -> Self {
        return Self {
            line,
            problem: format!("the marker is stale: {happened} in {}", tests.join(", ")),
        };
    }
}

#[derive(Debug)]
struct Marked {
    line: Line,
    reason: String,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct FunctionResult<'r> {
    key: String,
    span: Span,
    in_report: bool,
    uncovered_lines: Vec<Line>,
    unreachable_lines: Vec<UnreachableLine>,
    unseen_outcomes: Vec<OutcomeFinding>,
    impossible_outcomes: Vec<ImpossibleOutcome>,
    loops_never_zero: Vec<NeverZero>,
    loops_non_empty: Vec<NonEmptyLoop>,
    loops_never_twice: Vec<LoopFinding>,
    stray_markers: Vec<MarkerFinding>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    outcomes_outside_tests: Vec<OutcomeOutside>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    loops_outside_tests: Vec<LoopOutside>,
    #[serde(borrow)]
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

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct FileResult<'r> {
    path: SourcePath,
    #[serde(borrow)]
    functions: Vec<FunctionResult<'r>>,
}

#[derive(Debug, Clone, Copy)]
enum Question {
    Match(u32),
    Branch(Branch),
}

#[derive(Debug)]
struct OutcomeCandidate {
    finding: OutcomeFinding,
    question: Question,
    marked: Option<Marked>,
}

const fn test_of(branch: BranchKind) -> Option<Test> {
    return match branch {
        BranchKind::If | BranchKind::ElseIf => Some(Test::If),
        BranchKind::Ternary => Some(Test::Ternary),
        BranchKind::ShortTernary => Some(Test::ShortTernary),
        BranchKind::And | BranchKind::LogicalAnd => Some(Test::And),
        BranchKind::Or | BranchKind::LogicalOr => Some(Test::Or),
        BranchKind::Coalesce | BranchKind::CoalesceAssign => Some(Test::Coalesce),
        BranchKind::NullsafeProperty | BranchKind::NullsafeMethodCall => Some(Test::Nullsafe),
        BranchKind::Isset => None,
    };
}

const fn ruled_out(test: Test, always: Always) -> Option<EdgeKind> {
    return match (test, always) {
        (Test::If | Test::Ternary, Always::Truthy) => Some(EdgeKind::IfFalse),
        (Test::If | Test::Ternary, Always::Falsy) => Some(EdgeKind::IfTrue),
        (Test::ShortTernary, Always::Truthy) => Some(EdgeKind::TernaryFallback),
        (Test::ShortTernary, Always::Falsy) => Some(EdgeKind::TernaryValue),
        (Test::And, Always::Truthy) | (Test::Or, Always::Falsy) => Some(EdgeKind::ShortCircuit),
        (Test::And, Always::Falsy) | (Test::Or, Always::Truthy) => Some(EdgeKind::Evaluate),
        (Test::Coalesce, Always::NonNull) => Some(EdgeKind::CoalesceFallback),
        (Test::Coalesce, Always::Null) => Some(EdgeKind::CoalesceValue),
        (Test::Nullsafe, Always::NonNull) => Some(EdgeKind::NullsafeNull),
        (Test::Nullsafe, Always::Null) => Some(EdgeKind::NullsafeValue),
        _ => None,
    };
}

fn proof(question: Question, kind: EdgeKind, typed: &Answered) -> Option<(Fact, &str)> {
    return match question {
        Question::Match(offset) => typed
            .matches
            .get(&offset)
            .map(|r#type| return (Fact::Exhaustive, r#type.as_str())),
        Question::Branch(branch) => typed
            .branches
            .get(&branch)
            .filter(|(always, _)| return ruled_out(branch.test, *always) == Some(kind))
            .map(|(always, r#type)| return (Fact::of(*always), r#type.as_str())),
    };
}

#[derive(Debug)]
struct EndCandidate {
    line: Line,
    offset: u32,
    marked: Option<Marked>,
}

#[derive(Debug)]
struct AnalysedCandidate {
    finding: LoopFinding,
    offset: u32,
    marked: Option<Marked>,
}

#[derive(Debug)]
struct Evaluated<'r> {
    result: FunctionResult<'r>,
    outcomes: Vec<OutcomeCandidate>,
    analysed: Vec<AnalysedCandidate>,
    end: Option<EndCandidate>,
}

impl EndCandidate {
    fn settle(self, result: &mut FunctionResult<'_>, typed: Option<&Answered>) {
        let proven = typed
            .and_then(|typed| return typed.ends.get(&self.offset))
            .map(|r#type| {
                return Ended::Type {
                    r#type: r#type.clone(),
                };
            });
        let subject = format!("line {} cannot run", self.line);
        if let Some(because) = settled(
            proven,
            self.marked,
            &subject,
            &mut result.stray_markers,
            |reason| return Ended::Marker { reason },
        ) {
            result
                .uncovered_lines
                .retain(|line| return *line != self.line);
            result.unreachable_lines.push(UnreachableLine {
                line: self.line,
                because,
            });
        }
    }
}

fn settled<P: fmt::Display>(
    proven: Option<P>,
    marked: Option<Marked>,
    subject: &dyn fmt::Display,
    markers: &mut Vec<MarkerFinding>,
    by_marker: impl FnOnce(String) -> P,
) -> Option<P> {
    return match (proven, marked) {
        (Some(proven), marked) => {
            if let Some(marked) = marked {
                markers.push(MarkerFinding::redundant(
                    marked.line,
                    format_args!("{subject}: {proven}"),
                ));
            }
            Some(proven)
        }
        (None, Some(marked)) => Some(by_marker(marked.reason)),
        (None, None) => None,
    };
}

impl<'r> Evaluated<'r> {
    fn finish(self, typed: Option<&Answered>) -> FunctionResult<'r> {
        let Self {
            mut result,
            outcomes,
            analysed,
            end,
        } = self;
        for candidate in analysed {
            let iteration = typed.and_then(|typed| return typed.loops.get(&candidate.offset));
            let proven = match iteration {
                Some(Iteration::NonEmpty { r#type }) => Some(NonEmpty::Type {
                    r#type: r#type.clone(),
                }),
                Some(Iteration::Entered { first }) => Some(NonEmpty::Bounds { first: *first }),
                Some(Iteration::MaybeEmpty { .. } | Iteration::MaybeSkipped) | None => None,
            };
            let subject = format!("loop {} cannot run zero times", candidate.finding.id);
            match settled(
                proven,
                candidate.marked,
                &subject,
                &mut result.stray_markers,
                |reason| return NonEmpty::Marker { reason },
            ) {
                Some(because) => result.loops_non_empty.push(NonEmptyLoop {
                    looped: candidate.finding,
                    because,
                }),
                None => result.loops_never_zero.push(NeverZero {
                    looped: candidate.finding,
                    iterates: match iteration {
                        Some(Iteration::MaybeEmpty { r#type }) => r#type.clone(),
                        _ => None,
                    },
                }),
            }
        }
        for candidate in outcomes {
            let proven = typed
                .and_then(|typed| {
                    return proof(candidate.question, candidate.finding.kind, typed);
                })
                .map(|(is, r#type)| {
                    return Proof::Type {
                        r#type: r#type.to_owned(),
                        is,
                    };
                });
            let subject = format!(
                "outcome {} {:?} cannot be taken",
                candidate.finding.id, candidate.finding.kind
            );
            match settled(
                proven,
                candidate.marked,
                &subject,
                &mut result.stray_markers,
                |reason| return Proof::Marker { reason },
            ) {
                Some(because) => result.impossible_outcomes.push(ImpossibleOutcome {
                    outcome: candidate.finding,
                    because,
                }),
                None => result.unseen_outcomes.push(candidate.finding),
            }
        }
        if let Some(end) = end {
            end.settle(&mut result, typed);
        }
        result
            .loops_never_zero
            .sort_by_key(|never| return never.looped.id);
        result
            .loops_non_empty
            .sort_by_key(|known| return known.looped.id);
        result
            .impossible_outcomes
            .sort_by_key(|impossible| return impossible.outcome.id);
        result
            .unseen_outcomes
            .sort_by_key(|finding| return finding.id);
        result
            .stray_markers
            .sort_by_key(|marker| return marker.line);
        return result;
    }
}

#[derive(Debug)]
struct EvaluatedFile<'r> {
    path: SourcePath,
    functions: Vec<Evaluated<'r>>,
}

impl<'r> EvaluatedFile<'r> {
    fn finish(self, typed: &Typed) -> FileResult<'r> {
        let answered = typed.file(&self.path);
        return FileResult {
            functions: self
                .functions
                .into_iter()
                .map(|function| return function.finish(answered))
                .collect(),
            path: self.path,
        };
    }

    fn needing_types(&self) -> impl Iterator<Item = String> {
        return self.functions.iter().flat_map(|function| {
            let outcomes = function.outcomes.iter().map(|candidate| {
                let finding = &candidate.finding;
                return format!(
                    "outcome {} {:?} at {} of {}",
                    finding.id,
                    finding.kind,
                    finding.location(),
                    self.path
                );
            });
            let loops = function.analysed.iter().map(|candidate| {
                let looped = &candidate.finding;
                return format!(
                    "loop {} ({:?}, line {}) of {}",
                    looped.id, looped.kind, looped.line, self.path
                );
            });
            let ends = function.end.iter().map(|end| {
                return format!("whether line {} of {} can run", end.line, self.path);
            });
            return outcomes.chain(loops).chain(ends);
        });
    }

    fn sites(&self) -> Sites {
        let mut sites = Sites::default();
        for function in &self.functions {
            sites.loops.extend(
                function
                    .analysed
                    .iter()
                    .map(|candidate| return candidate.offset),
            );
            for candidate in &function.outcomes {
                match candidate.question {
                    Question::Match(offset) => {
                        sites.matches.insert(offset);
                    }
                    Question::Branch(branch) => {
                        sites.branches.insert(branch);
                    }
                }
            }
            sites.ends.extend(
                function
                    .end
                    .as_ref()
                    .map(|candidate| return candidate.offset),
            );
        }
        return sites;
    }
}

#[derive(Debug, Serialize, Deserialize)]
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

#[derive(Debug, Serialize, Deserialize)]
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

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct Unmeasured {
    path: String,
    reason: String,
}

#[derive(Debug, Serialize, Deserialize, Clone, Copy, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
enum VerdictName {
    Pass,
    Findings,
}

#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct GateResult<'r> {
    verdict: VerdictName,
    findings: usize,
    #[serde(borrow)]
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
        .filter_map(|index| return tests.test(*index))
        .collect();
}

fn bucket_labels(tests: &TestTable, hits: &HitSet) -> Vec<String> {
    return hits
        .as_slice()
        .iter()
        .filter_map(|index| return tests.subject(*index)?.bucket())
        .map(ToString::to_string)
        .collect();
}

fn subject_labels(tests: &TestTable, hits: &HitSet) -> Vec<String> {
    return hits
        .as_slice()
        .iter()
        .filter_map(|index| return tests.subject(*index))
        .map(ToString::to_string)
        .collect();
}

fn outside_only(tests: &TestTable, hits: &HitSet) -> Option<Vec<String>> {
    if hits.is_empty() || !test_names(tests, hits).is_empty() {
        return None;
    }
    return Some(bucket_labels(tests, hits));
}

const fn is_typed(kind: EdgeKind) -> bool {
    return matches!(
        kind,
        EdgeKind::MatchNoArm
            | EdgeKind::IfTrue
            | EdgeKind::IfFalse
            | EdgeKind::TernaryValue
            | EdgeKind::TernaryFallback
            | EdgeKind::Evaluate
            | EdgeKind::ShortCircuit
            | EdgeKind::CoalesceValue
            | EdgeKind::CoalesceFallback
            | EdgeKind::NullsafeValue
            | EdgeKind::NullsafeNull
    );
}

fn outcome_construct<'s>(
    function_source: &'s FunctionSource,
    matching: &Matching,
    outcome: &Outcome,
) -> Option<&'s Construct> {
    let location = matching
        .location(outcome.site(), outcome.kind().get())?
        .ok()?;
    return function_source.construct(&location);
}

fn marked(construct: &Construct, claim: Claim) -> Option<Marked> {
    return construct
        .marker()
        .filter(|marker| return marker.claim == claim)
        .map(|marker| {
            return Marked {
                line: construct.span().start().line(),
                reason: marker.reason.clone(),
            };
        });
}

fn question(construct: &Construct, kind: EdgeKind) -> Option<Question> {
    if !is_typed(kind) {
        return None;
    }
    return match construct.kind() {
        ConstructKind::Match if kind == EdgeKind::MatchNoArm => {
            Some(Question::Match(construct.offset()))
        }
        ConstructKind::Branch(branch) => test_of(branch).map(|test| {
            return Question::Branch(Branch {
                start: construct.offset(),
                end: construct.end_offset(),
                test,
            });
        }),
        _ => None,
    };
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
    impossible_outcomes: Vec<ImpossibleOutcome>,
    outcomes: Vec<OutcomeCandidate>,
    loops_never_zero: Vec<NeverZero>,
    loops_non_empty: Vec<NonEmptyLoop>,
    analysed: Vec<AnalysedCandidate>,
    loops_never_twice: Vec<LoopFinding>,
    stale_markers: Vec<MarkerFinding>,
}

fn outcomes_outside_tests(
    tests: &TestTable,
    function: &Function,
    within: &impl Fn(Line) -> bool,
) -> Vec<OutcomeOutside> {
    return function
        .outcomes
        .as_slice()
        .iter()
        .filter(|outcome| {
            return outcome.kind().get().counts_toward_verdict() && within(outcome.line());
        })
        .filter_map(|outcome| {
            let outside = outside_only(tests, outcome.hits())?;
            return Some(OutcomeOutside {
                outcome: OutcomeFinding::of(outcome),
                outside,
            });
        })
        .collect();
}

fn loops_outside_tests(
    tests: &TestTable,
    function: &Function,
    within: &impl Fn(Line) -> bool,
) -> Vec<LoopOutside> {
    let finding = |looped: &Loop| {
        return LoopFinding {
            id: looped.id(),
            kind: looped.kind().get(),
            line: looped.line(),
        };
    };
    return function
        .loops
        .as_slice()
        .iter()
        .filter(|looped| return within(looped.line()))
        .flat_map(|looped| {
            let zero = looped
                .zero()
                .and_then(|zero| return outside_only(tests, zero))
                .map(|outside| return (Ran::Zero, outside));
            let twice =
                outside_only(tests, looped.second()).map(|outside| return (Ran::Twice, outside));
            return zero.into_iter().chain(twice).map(|(ran, outside)| {
                return LoopOutside {
                    looped: finding(looped),
                    ran,
                    outside,
                };
            });
        })
        .collect();
}

fn never_zero(looped: &Loop) -> bool {
    return looped.zero().is_some_and(HitSet::is_empty);
}

fn unseen_outcomes<'f>(function: &'f Function, within: &impl Fn(Line) -> bool) -> Vec<&'f Outcome> {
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
    return function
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
}

fn stale_outcome_markers(
    tests: &TestTable,
    function_source: &FunctionSource,
    function: &Function,
    matching: &Matching,
    within: &impl Fn(Line) -> bool,
) -> Vec<MarkerFinding> {
    let mut stale = BTreeMap::new();
    for outcome in function.outcomes.as_slice() {
        if outcome.hits().is_empty() || !within(outcome.line()) {
            continue;
        }
        let kind = outcome.kind().get();
        let Some(construct) = outcome_construct(function_source, matching, outcome) else {
            continue;
        };
        let Some(marked) = marked(construct, Claim::Impossible(kind)) else {
            continue;
        };
        stale.entry(construct.offset()).or_insert_with(|| {
            return MarkerFinding::stale(
                marked.line,
                format_args!("outcome {} {kind:?} was taken", outcome.id()),
                &subject_labels(tests, outcome.hits()),
            );
        });
    }
    return stale.into_values().collect();
}

fn stale_markers(
    tests: &TestTable,
    function_source: &FunctionSource,
    function: &Function,
    matching: &Matching,
    within: &impl Fn(Line) -> bool,
    loops: &[&Loop],
) -> Vec<MarkerFinding> {
    let outcomes = stale_outcome_markers(tests, function_source, function, matching, within);
    let loops = loops.iter().filter_map(|looped| {
        let zero = looped.zero().filter(|zero| return !zero.is_empty())?;
        let construct = loop_construct(function_source, matching, looped.site())?;
        let marked = marked(construct, Claim::NonEmpty)?;
        return Some(MarkerFinding::stale(
            marked.line,
            format_args!("loop {} ran zero times", looped.id()),
            &subject_labels(tests, zero),
        ));
    });
    return outcomes.into_iter().chain(loops).collect();
}

fn measure(
    tests: &TestTable,
    function_source: &FunctionSource,
    function: &Function,
    within: impl Fn(Line) -> bool,
) -> Measured {
    let unseen = unseen_outcomes(function, &within);
    let loops: Vec<&Loop> = function
        .loops
        .as_slice()
        .iter()
        .filter(|looped| return within(looped.line()))
        .collect();
    let mut measured = Measured::default();
    let marks = function_source
        .constructs()
        .iter()
        .any(|construct| return construct.marker().is_some());
    let needs_matching = marks
        || unseen
            .iter()
            .any(|outcome| return is_typed(outcome.kind().get()))
        || loops.iter().any(|looped| return never_zero(looped));
    let matching = needs_matching.then(|| {
        let probes: Vec<OutcomeRef> = source::outcome_refs(function)
            .into_iter()
            .map(|(_, probe)| return probe)
            .collect();
        return function_source.match_outcomes(&probes);
    });
    if marks && let Some(matching) = &matching {
        measured.stale_markers =
            stale_markers(tests, function_source, function, matching, &within, &loops);
    }
    for outcome in unseen {
        let finding = OutcomeFinding::of(outcome);
        let kind = outcome.kind().get();
        let construct = matching.as_ref().and_then(|matching| {
            return outcome_construct(function_source, matching, outcome);
        });
        let marked = construct.and_then(|construct| {
            return marked(construct, Claim::Impossible(kind));
        });
        match (
            construct.and_then(|construct| return question(construct, kind)),
            marked,
        ) {
            (Some(question), marked) => measured.outcomes.push(OutcomeCandidate {
                finding,
                question,
                marked,
            }),
            (None, Some(marked)) => measured.impossible_outcomes.push(ImpossibleOutcome {
                outcome: finding,
                because: Proof::Marker {
                    reason: marked.reason,
                },
            }),
            (None, None) => measured.unseen_outcomes.push(finding),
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
            let marked = construct.and_then(|construct| return marked(construct, Claim::NonEmpty));
            match (construct, marked) {
                (Some(construct), marked)
                    if matches!(
                        construct.kind(),
                        ConstructKind::Loop(LoopKind::Foreach | LoopKind::For)
                    ) =>
                {
                    measured.analysed.push(AnalysedCandidate {
                        finding: finding(),
                        offset: construct.offset(),
                        marked,
                    });
                }
                (_, Some(marked)) => measured.loops_non_empty.push(NonEmptyLoop {
                    looped: finding(),
                    because: NonEmpty::Marker {
                        reason: marked.reason,
                    },
                }),
                (_, None) => measured.loops_never_zero.push(NeverZero {
                    looped: finding(),
                    iterates: None,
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
            tests: test_names(tests, hits)
                .into_iter()
                .map(Cow::Borrowed)
                .collect(),
            outside: bucket_labels(tests, hits),
        });
    }
    let end = uncovered_lines
        .last()
        .filter(|line| return **line == last)
        .map(|_| {
            return EndCandidate {
                line: last,
                offset: function_source.end_offset(),
                marked: function_source.closing_marker().map(|reason| {
                    return Marked {
                        line: last,
                        reason: reason.to_owned(),
                    };
                }),
            };
        });
    let Measured {
        unseen_outcomes,
        impossible_outcomes,
        outcomes,
        loops_never_zero,
        loops_non_empty,
        analysed,
        loops_never_twice,
        stale_markers,
    } = measured.map_or_else(Measured::default, |function| {
        return measure(tests, function_source, function, within);
    });
    let (outcomes_outside_tests, loops_outside_tests) =
        measured.map_or_else(Default::default, |function| {
            return (
                outcomes_outside_tests(tests, function, &within),
                loops_outside_tests(tests, function, &within),
            );
        });
    let stale_closing = function_source
        .closing_marker()
        .and_then(|_| return file.lines.get(&last))
        .filter(|hits| return !hits.is_empty())
        .map(|hits| {
            return MarkerFinding::stale(
                last,
                format_args!("line {last} ran"),
                &subject_labels(tests, hits),
            );
        });
    return Some(Evaluated {
        result: FunctionResult {
            key: function_source.key().to_string(),
            span: function_source.span(),
            in_report: measured.is_some(),
            uncovered_lines,
            unreachable_lines: Vec::new(),
            unseen_outcomes,
            impossible_outcomes,
            loops_never_zero,
            loops_non_empty,
            loops_never_twice,
            stray_markers: source
                .stray_markers()
                .iter()
                .filter(|marker| return owner_of_line(functions, marker.line) == Some(index))
                .map(MarkerFinding::stray)
                .chain(stale_markers)
                .chain(stale_closing)
                .collect(),
            outcomes_outside_tests,
            loops_outside_tests,
            lines,
        },
        outcomes,
        analysed,
        end,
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
    return Ok(EvaluatedFile {
        path,
        functions: results,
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
                reason: Unmeasurable::NotPhp.to_string(),
            });
            continue;
        }
        match canonical(&header.paths.disk_path(&path))? {
            Some(disk) => candidates.push((path, changes, disk)),
            None => unmeasured.push(Unmeasured {
                path: path.to_string(),
                reason: Unmeasurable::Missing.to_string(),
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
                reason: reason.to_string(),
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
                reason: Unmeasurable::OutsideRoot.to_string(),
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
    let wanted: outcomes::Wanted = evaluated
        .iter()
        .map(|file| return (file.path.clone(), file.sites()))
        .filter(|(_, sites)| return !sites.is_empty())
        .collect();
    let typed = outcomes::resolve(&header.paths, base, wanted).map_err(|failure| {
        let mut needing = evaluated.iter().flat_map(EvaluatedFile::needing_types);
        let Some(first) = needing.next() else {
            return failure;
        };
        let others = needing.count();
        let more = if others == 0 {
            String::new()
        } else {
            format!(" and {others} more")
        };
        return Failure {
            severity: failure.severity,
            message: format!("{failure}; the analyzer's types were needed to decide {first}{more}"),
        };
    })?;
    let files: Vec<FileResult<'_>> = evaluated
        .into_iter()
        .map(|file| return file.finish(&typed))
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
    for unreachable in &function.unreachable_lines {
        writeln!(
            out,
            "    line {} cannot run: {}",
            unreachable.line, unreachable.because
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
    for impossible in &function.impossible_outcomes {
        writeln!(
            out,
            "    outcome {} {:?} at {} cannot be taken: {}",
            impossible.outcome.id,
            impossible.outcome.kind,
            impossible.outcome.location(),
            impossible.because,
        )?;
    }
    for never in &function.loops_never_zero {
        let looped = &never.looped;
        write!(
            out,
            "    loop {} ({:?}, line {}) never ran zero times",
            looped.id, looped.kind, looped.line
        )?;
        match &never.iterates {
            Some(iterates) => writeln!(out, "; it iterates {iterates}, which may be empty")?,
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
    return render_outside(out, function);
}

fn render_outside(out: &mut dyn Write, function: &FunctionResult<'_>) -> io::Result<()> {
    for outside in &function.outcomes_outside_tests {
        writeln!(
            out,
            "    outcome {} {:?} at {} was taken only outside tests: {}",
            outside.outcome.id,
            outside.outcome.kind,
            outside.outcome.location(),
            outside.outside.join(", ")
        )?;
    }
    for outside in &function.loops_outside_tests {
        writeln!(
            out,
            "    loop {} ({:?}, line {}) {} only outside tests: {}",
            outside.looped.id,
            outside.looped.kind,
            outside.looped.line,
            outside.ran,
            outside.outside.join(", ")
        )?;
    }
    for line in &function.lines {
        let mut ran = Vec::with_capacity(2);
        if !line.tests.is_empty() {
            ran.push(line.tests.join(", "));
        }
        if !line.outside.is_empty() {
            ran.push(format!("outside tests: {}", line.outside.join(", ")));
        }
        if !ran.is_empty() {
            writeln!(out, "    line {}: {}", line.line, ran.join("; "))?;
        }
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

#[cfg(test)]
mod tests {
    use super::GateResult;

    const OPENING: &str = "JSON output (one line):\n\n```json\n";

    fn documented() -> String {
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../docs/cli.md");
        let docs = std::fs::read_to_string(path).unwrap();
        let start = docs.find(OPENING).unwrap().saturating_add(OPENING.len());
        let rest = docs.get(start..).unwrap();
        let end = rest.find("\n```").unwrap();
        return rest.get(..end).unwrap().to_owned();
    }

    #[test]
    fn the_documented_json_output_is_the_gate_output_type() {
        let documented = documented();
        let parsed: GateResult<'_> = serde_json::from_str(&documented).unwrap();
        assert_eq!(
            serde_json::to_value(&parsed).unwrap(),
            serde_json::from_str::<serde_json::Value>(&documented).unwrap(),
            "every field docs/cli.md shows is one the gate writes, spelled and nested as it writes it"
        );
    }
}
