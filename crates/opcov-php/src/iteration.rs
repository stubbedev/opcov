mod callbacks;
mod keys;
mod returns;

use std::cell::{Cell, RefCell};
use std::collections::{BTreeMap, BTreeSet};
use std::fmt;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::symbol::SymbolKind;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    AnonymousClass, ArrowFunction, Assignment, BinaryOperator, Call, Class,
    ClassLikeMemberSelector, Closure, Enum, Expression, For, Foreach, Function, FunctionCall,
    Method, MethodCall, Program, PropertyHook, Trait, UnaryPrefix, Variable,
};
use mago_syntax::walker::Walker;
use mago_word::{Word, ascii_lowercase_word, word};
use serde::{Deserialize, Serialize};

use crate::analysis::{Analyses, with_analysis};
use crate::index::{Index, Source};
use crate::inferred::{FunctionId, Subtypes, callees, subtypes};
use crate::laravel::{Attribute, model_attribute};
use crate::sites::{Callee, ClassReference, Collector, Link, Name, Site, Sites};
use crate::syntax::is_this;
use callbacks::{CHUNKING, Chunking, RELATION};
use keys::Keys;
use mago_allocator::LocalArena;
use returns::{Composes, Enclosing, Ending, Gap, Prover, Reached, inside};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub enum Comparison {
    #[serde(rename = "<")]
    Less,
    #[serde(rename = "<=")]
    AtMost,
    #[serde(rename = ">")]
    Greater,
    #[serde(rename = ">=")]
    AtLeast,
    #[serde(rename = "==")]
    Equal,
    #[serde(rename = "!=")]
    NotEqual,
    #[serde(rename = "===")]
    Identical,
    #[serde(rename = "!==")]
    NotIdentical,
}

impl Comparison {
    const fn of(operator: &BinaryOperator<'_>) -> Option<Self> {
        return match operator {
            BinaryOperator::LessThan(_) => Some(Self::Less),
            BinaryOperator::LessThanOrEqual(_) => Some(Self::AtMost),
            BinaryOperator::GreaterThan(_) => Some(Self::Greater),
            BinaryOperator::GreaterThanOrEqual(_) => Some(Self::AtLeast),
            BinaryOperator::Equal(_) => Some(Self::Equal),
            BinaryOperator::NotEqual(_) | BinaryOperator::AngledNotEqual(_) => Some(Self::NotEqual),
            BinaryOperator::Identical(_) => Some(Self::Identical),
            BinaryOperator::NotIdentical(_) => Some(Self::NotIdentical),
            _ => None,
        };
    }

    const fn holds(self, left: i64, right: i64) -> bool {
        return match self {
            Self::Less => left < right,
            Self::AtMost => left <= right,
            Self::Greater => left > right,
            Self::AtLeast => left >= right,
            Self::Equal | Self::Identical => left == right,
            Self::NotEqual | Self::NotIdentical => left != right,
        };
    }

    const fn symbol(self) -> &'static str {
        return match self {
            Self::Less => "<",
            Self::AtMost => "<=",
            Self::Greater => ">",
            Self::AtLeast => ">=",
            Self::Equal => "==",
            Self::NotEqual => "!=",
            Self::Identical => "===",
            Self::NotIdentical => "!==",
        };
    }

    const fn flip(self) -> Self {
        return match self {
            Self::Less => Self::Greater,
            Self::AtMost => Self::AtLeast,
            Self::Greater => Self::Less,
            Self::AtLeast => Self::AtMost,
            Self::Equal => Self::Equal,
            Self::NotEqual => Self::NotEqual,
            Self::Identical => Self::Identical,
            Self::NotIdentical => Self::NotIdentical,
        };
    }

    const fn negate(self) -> Self {
        return match self {
            Self::Less => Self::AtLeast,
            Self::AtMost => Self::Greater,
            Self::Greater => Self::AtMost,
            Self::AtLeast => Self::Less,
            Self::Equal => Self::NotEqual,
            Self::NotEqual => Self::Equal,
            Self::Identical => Self::NotIdentical,
            Self::NotIdentical => Self::Identical,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub struct Check {
    pub left: i64,
    pub comparison: Comparison,
    pub right: i64,
}

impl fmt::Display for Check {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(
            formatter,
            "{} {} {}",
            self.left,
            self.comparison.symbol(),
            self.right
        );
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "iteration")]
pub enum Iteration {
    NonEmpty {
        r#type: String,
    },
    Returned {
        methods: Vec<String>,
    },
    Chunked {
        method: String,
    },
    MaybeEmpty {
        r#type: Option<String>,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        unproven: Option<Unproven>,
    },
    Entered {
        first: Check,
    },
    Guarded {
        reason: String,
    },
    MaybeSkipped,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "why")]
pub enum Unproven {
    Return {
        method: String,
        line: u32,
    },
    FallsThrough {
        method: String,
    },
    Generator {
        method: String,
    },
    Unread {
        method: String,
    },
    Dispatch {
        method: String,
    },
    ChunkReceiver {
        method: String,
    },
    ChunkParameter {
        method: String,
        parameter: String,
    },
    ChunkKept {
        method: String,
        parameter: String,
    },
    ChunkRows {
        method: String,
        key: String,
    },
    ChunkAttribute {
        method: String,
        model: String,
        key: String,
    },
    ChunkMacro {
        method: String,
    },
    ChunkUnfollowed {
        method: String,
    },
    ChunkKeys {
        method: String,
        gap: KeyGap,
    },
    Data,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "gap")]
pub enum KeyGap {
    Followed {
        method: String,
    },
    OuterJoin {
        method: String,
    },
    Selected {
        key: String,
    },
    Attribute {
        model: String,
        key: String,
    },
    Helper {
        function: String,
    },
    Values,
    Constraint {
        method: String,
    },
    Join {
        table: String,
    },
    GlobalScope {
        model: String,
    },
    SoftDeletes {
        model: String,
    },
    Connection {
        model: String,
    },
    Table {
        model: String,
    },
    NoWhereIn,
    NoForeignKey {
        table: String,
        column: String,
    },
    Nullable {
        table: String,
        column: String,
    },
    NoTable {
        table: String,
    },
    NoColumn {
        table: String,
        column: String,
    },
    Schema {
        table: String,
        column: String,
        path: String,
        line: u32,
    },
    References {
        table: String,
        column: String,
        references: String,
        queried: String,
    },
}

impl fmt::Display for KeyGap {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Followed { method } if method.is_empty() => write!(
                formatter,
                "it builds the query from an expression opcov does not follow"
            ),
            Self::Followed { method } => {
                write!(formatter, "it calls {method}, which opcov does not follow")
            }
            Self::OuterJoin { method } => write!(
                formatter,
                "the chunk query's {method} may leave the plucked column null"
            ),
            Self::Selected { key } => write!(
                formatter,
                "no column the chunk query selects gives the rows' {key}"
            ),
            Self::Attribute { model, key } => write!(
                formatter,
                "the {key} attribute of {model} may not hold the column's value"
            ),
            Self::Helper { function } => write!(
                formatter,
                "{function} is not proven to return the ids it is given"
            ),
            Self::Values => write!(
                formatter,
                "the whereIn values are not ids plucked from the chunk"
            ),
            Self::Constraint { method } => write!(
                formatter,
                "the query also calls {method}, which may filter out every row"
            ),
            Self::Join { table } => write!(formatter, "the query joins {table}"),
            Self::GlobalScope { model } => write!(formatter, "{model} has a global scope"),
            Self::SoftDeletes { model } => write!(
                formatter,
                "{model} uses SoftDeletes and the query does not call withTrashed()"
            ),
            Self::Connection { model } => write!(
                formatter,
                "{model} names a database connection, so the migrations may not describe its table"
            ),
            Self::Table { model } => write!(formatter, "opcov cannot tell the table of {model}"),
            Self::NoWhereIn => write!(formatter, "the query has no single whereIn"),
            Self::NoForeignKey { table, column } => write!(
                formatter,
                "{table}.{column} has no foreign key in the migrations"
            ),
            Self::Nullable { table, column } => write!(formatter, "{table}.{column} is nullable"),
            Self::NoTable { table } => write!(formatter, "no migration creates {table}"),
            Self::NoColumn { table, column } => {
                write!(formatter, "no migration creates {table}.{column}")
            }
            Self::Schema {
                table,
                column,
                path,
                line,
            } => write!(
                formatter,
                "opcov cannot follow the schema change on line {line} of {path}, so the foreign key of {table}.{column} is unknown"
            ),
            Self::References {
                table,
                column,
                references,
                queried,
            } => write!(
                formatter,
                "{table}.{column} references {references}, not {queried}"
            ),
        };
    }
}

impl fmt::Display for Unproven {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Return { method, line } => write!(
                formatter,
                "the return on line {line} of {method} may be empty"
            ),
            Self::FallsThrough { method } => write!(
                formatter,
                "{method} can end without a return and declares no return type"
            ),
            Self::Generator { method } => write!(formatter, "{method} is a generator"),
            Self::Unread { method } => {
                write!(formatter, "the body of {method} is not in the index")
            }
            Self::Dispatch { method } => write!(
                formatter,
                "not every method a call to {method} can run is in the index"
            ),
            Self::ChunkReceiver { method } => write!(
                formatter,
                "{method} is not the chunk method of a Laravel query or Eloquent builder"
            ),
            Self::ChunkParameter { method, parameter } => write!(
                formatter,
                "the parameter {parameter} of the callback of {method} is not a by-value Laravel Collection opcov trusts"
            ),
            Self::ChunkKept { method, parameter } => write!(
                formatter,
                "{method} passes {parameter} a non-empty chunk, but the loop does not iterate a value proven to keep it non-empty"
            ),
            Self::ChunkRows { method, key } => write!(
                formatter,
                "opcov cannot read the type of the rows {method} passes, so groupBy('{key}') may put a row in no group"
            ),
            Self::ChunkAttribute { method, model, key } => write!(
                formatter,
                "the {key} attribute of {model} may hold an array, so groupBy('{key}') on the rows {method} passes may put a row in no group"
            ),
            Self::ChunkMacro { method } => write!(
                formatter,
                "a macro may replace {method}, which Relation would otherwise forward to the Eloquent builder"
            ),
            Self::ChunkKeys { method, gap } => write!(
                formatter,
                "{method} passes a non-empty chunk, but opcov cannot prove the loop's query finds a row: {gap}"
            ),
            Self::ChunkUnfollowed { method } => write!(
                formatter,
                "the loop is inside a statement opcov does not follow from the start of the callback of {method}"
            ),
            Self::Data => write!(
                formatter,
                "whether it holds an element depends on the data it iterates"
            ),
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TypedLoop {
    pub offset: u32,
    pub iteration: Iteration,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "file")]
pub enum Iterations {
    NotIndexed,
    Analysed { loops: Vec<TypedLoop> },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum IterationError {
    Analysis { path: String, error: String },
    NoLoop { path: String, offset: u32 },
}

impl fmt::Display for IterationError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Analysis { path, error } => write!(
                formatter,
                "cannot type the loops of {path}: the analyzer failed: {error}"
            ),
            Self::NoLoop { path, offset } => write!(
                formatter,
                "cannot type the loop at byte {offset} of {path}: the indexed copy of the file has no foreach or for loop there"
            ),
        };
    }
}

impl std::error::Error for IterationError {}

fn non_empty(union: &TUnion) -> bool {
    return !union.types.is_empty()
        && union.types.iter().all(|atomic| {
            return matches!(atomic, TAtomic::Array(array) if array.is_truthy());
        });
}

fn known_count(union: &TUnion) -> Option<usize> {
    let mut count: Option<usize> = None;
    for atomic in union.types.iter() {
        let TAtomic::Array(array) = atomic else {
            return None;
        };
        let known = match array {
            TArray::List(list) => list.get_known_elements().map(|elements| {
                return elements
                    .values()
                    .filter(|(optional, _)| return !*optional)
                    .count();
            }),
            TArray::Keyed(keyed) => keyed.get_known_items().map(|items| {
                return items
                    .values()
                    .filter(|(optional, _)| return !*optional)
                    .count();
            }),
        }?;
        count = Some(count.map_or(known, |current| return current.min(known)));
    }
    return count;
}

fn slice_non_empty(source: &TUnion, offset: i64, length: i64) -> bool {
    if offset < 0 || length == 0 {
        return false;
    }
    let Ok(offset) = usize::try_from(offset) else {
        return false;
    };
    let dropped = if length < 0 { length.unsigned_abs() } else { 0 };
    let Ok(dropped) = usize::try_from(dropped) else {
        return false;
    };
    let Some(count) = known_count(source) else {
        return false;
    };
    return offset
        .checked_add(dropped)
        .is_some_and(|bound| return count > bound);
}

fn sliced_expression(
    expression: &Expression<'_>,
    names: &ResolvedNames<'_>,
    metadata: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
) -> bool {
    let Expression::Call(Call::Function(call)) = bare(expression) else {
        return false;
    };
    let sliced =
        returns::builtin(call, names, metadata).is_some_and(|name| return name == b"array_slice");
    return sliced && slice_keeps_an_element(call, artifacts);
}

fn slice_keeps_an_element(call: &FunctionCall<'_>, artifacts: &AnalysisArtifacts) -> bool {
    let Some(arguments) = returns::positional(&call.argument_list) else {
        return false;
    };
    let [source, offset, length] = arguments.as_slice() else {
        return false;
    };
    let (Some(offset), Some(length)) = (
        returns::integer(offset, artifacts),
        returns::integer(length, artifacts),
    ) else {
        return false;
    };
    let Some(source_type) = artifacts.get_expression_type(source) else {
        return false;
    };
    return slice_non_empty(source_type, offset, length);
}

fn chunked_expression(
    expression: &Expression<'_>,
    names: &ResolvedNames<'_>,
    metadata: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
) -> bool {
    let Expression::Call(Call::Function(call)) = bare(expression) else {
        return false;
    };
    let chunked =
        returns::builtin(call, names, metadata).is_some_and(|name| return name == b"array_chunk");
    return chunked && chunk_keeps_an_element(call, artifacts);
}

fn chunk_keeps_an_element(call: &FunctionCall<'_>, artifacts: &AnalysisArtifacts) -> bool {
    let Some(arguments) = returns::positional(&call.argument_list) else {
        return false;
    };
    let ([source, length] | [source, length, _]) = arguments.as_slice() else {
        return false;
    };
    let Some(length) = returns::integer(length, artifacts) else {
        return false;
    };
    if length < 1 {
        return false;
    }
    let Some(source_type) = artifacts.get_expression_type(source) else {
        return false;
    };
    return non_empty(source_type);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Aliasing {
    Unaliased,
    Referenced,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
struct Called {
    scope: Word,
    name: Word,
}

#[derive(Debug, Clone, Copy)]
struct Iterated<'ast, 'arena> {
    span: Span,
    expression: &'arena Expression<'arena>,
    aliasing: Aliasing,
    called: Option<Called>,
    callback: Option<Chunking<'ast, 'arena>>,
    body: Option<Enclosing<'ast, 'arena>>,
    variable: Option<&'ast [u8]>,
    scope: Option<Word>,
}

enum Answer {
    Known(Iteration),
    Called {
        called: Called,
        r#type: Option<String>,
    },
}

struct Composing<'a> {
    metadata: &'a CodebaseMetadata,
    subtypes: &'a Subtypes,
    proofs: Option<&'a Proofs>,
    scope: Cell<Option<Word>>,
    needed: RefCell<BTreeSet<FunctionId>>,
}

impl Composing<'_> {
    fn at(&self, scope: Option<Word>) {
        self.scope.set(scope);
    }

    fn record(&self, ids: impl IntoIterator<Item = FunctionId>) {
        self.needed.borrow_mut().extend(ids);
    }

    fn take(&self) -> BTreeSet<FunctionId> {
        return std::mem::take(&mut self.needed.borrow_mut());
    }
}

impl<'arena> Composes<'arena> for Composing<'_> {
    fn callees(&self, expression: &Expression<'arena>) -> Option<Vec<FunctionId>> {
        let name = called_name(expression)?;
        let scope = self.scope.get()?;
        return callees(
            self.metadata,
            self.subtypes,
            scope,
            ascii_lowercase_word(name),
        )
        .map(|ids| return ids.into_iter().collect());
    }

    fn needed(&self, ids: &[FunctionId]) {
        self.record(ids.iter().copied());
    }

    fn proven(&self, id: FunctionId) -> bool {
        return self
            .proofs
            .is_some_and(|proofs| return proofs.get(&id).is_some_and(Result::is_ok));
    }
}

fn iteration(iterated: Option<&TUnion>, found: &Iterated<'_, '_>, proven: bool) -> Answer {
    let r#type = iterated.map(|union| return union.get_id().to_string());
    if let (Some(union), Some(r#type)) = (iterated, &r#type)
        && found.aliasing == Aliasing::Unaliased
        && (non_empty(union) || proven)
    {
        return Answer::Known(Iteration::NonEmpty {
            r#type: r#type.clone(),
        });
    }
    return match found.called {
        Some(called) => Answer::Called { called, r#type },
        None => Answer::Known(Iteration::MaybeEmpty {
            r#type,
            unproven: Some(Unproven::Data),
        }),
    };
}

#[expect(
    clippy::too_many_arguments,
    reason = "the loop question carries its file's analysis and the seeds behind it"
)]
fn guarded<'arena>(
    iterated: &Iterated<'_, 'arena>,
    target: u32,
    index: &Index,
    names: &ResolvedNames<'arena>,
    artifacts: &AnalysisArtifacts,
    r#type: Option<&str>,
    composes: Option<&dyn Composes<'arena>>,
    asked: &Asked<'_>,
) -> Answer {
    let maybe_empty = || {
        return Answer::Known(Iteration::MaybeEmpty {
            r#type: r#type.map(str::to_owned),
            unproven: Some(Unproven::Data),
        });
    };
    let (Some(body), Some(variable)) = (iterated.body, iterated.variable) else {
        return maybe_empty();
    };
    if iterated.aliasing == Aliasing::Referenced {
        return maybe_empty();
    }
    let method = match body {
        Enclosing::Method(method) => Some(method),
        Enclosing::Function(_) | Enclosing::Closure(_) => None,
    };
    let parameter = method.and_then(|method| {
        return method
            .parameter_list
            .parameters
            .iter()
            .position(|parameter| return parameter.variable.name == variable);
    });
    let prover = composes.map_or_else(
        || return Prover::new(&index.metadata, names, artifacts),
        |composes| return Prover::new(&index.metadata, names, artifacts).with_composes(composes),
    );
    let reached = prover.body(body, target);
    if matches!(reached, Reached::MaybeEmpty(_) | Reached::Unfollowed)
        && let (Some(method), Some(parameter)) = (method, parameter)
    {
        let key = (
            String::from_utf8_lossy(method.name.value).into_owned(),
            parameter,
        );
        if asked.seeds.get(&key) == Some(&true) {
            let seeded = Prover::new(&index.metadata, names, artifacts)
                .with_seed(variable)
                .body(body, target);
            if matches!(seeded, Reached::NonEmpty(_)) {
                return Answer::Known(Iteration::Guarded {
                    reason: format!(
                        "every call passes {} non-empty",
                        String::from_utf8_lossy(variable)
                    ),
                });
            }
        } else if !asked.seeds.contains_key(&key) {
            asked.wanted.borrow_mut().insert(key);
        }
    }
    return match reached {
        Reached::NonEmpty(through) => Answer::Known(through.map_or_else(
            || {
                return Iteration::Guarded {
                    reason: format!(
                        "a guard before it proves {} non-empty",
                        String::from_utf8_lossy(variable)
                    ),
                };
            },
            |methods| {
                return Iteration::Returned {
                    methods: methods
                        .iter()
                        .map(|id| return index.method_name(*id))
                        .collect(),
                };
            },
        )),
        Reached::Entered(first) => Answer::Known(entered(first)),
        Reached::MaybeEmpty(_) | Reached::Unfollowed => maybe_empty(),
    };
}

fn probed<'arena>(
    body: Option<Enclosing<'_, 'arena>>,
    target: u32,
    index: &Index,
    names: &ResolvedNames<'arena>,
    artifacts: &AnalysisArtifacts,
    composes: Option<&dyn Composes<'arena>>,
) -> Iteration {
    let Some(body) = body else {
        return Iteration::MaybeSkipped;
    };
    let prover = composes.map_or_else(
        || return Prover::new(&index.metadata, names, artifacts),
        |composes| return Prover::new(&index.metadata, names, artifacts).with_composes(composes),
    );
    return match prover.body(body, target) {
        Reached::Entered(first) => entered(first),
        Reached::NonEmpty(_) | Reached::MaybeEmpty(_) | Reached::Unfollowed => {
            Iteration::MaybeSkipped
        }
    };
}

fn entered(first: Option<Check>) -> Iteration {
    return first.map_or_else(
        || {
            return Iteration::Guarded {
                reason: "a guard before it proves the loop entered".to_owned(),
            };
        },
        |first| return Iteration::Entered { first },
    );
}

#[derive(Debug, Clone, Copy)]
enum Side {
    Left,
    Right,
}

#[derive(Debug, Clone, Copy)]
struct FirstCheck {
    start: Span,
    comparison: Comparison,
    bound: Span,
    counter: Side,
}

#[derive(Debug, Clone, Copy)]
enum Found<'ast, 'arena> {
    Foreach(Iterated<'ast, 'arena>),
    For(
        Option<FirstCheck>,
        Option<Enclosing<'ast, 'arena>>,
        Option<Word>,
    ),
}

fn single_int(artifacts: &AnalysisArtifacts, span: &Span) -> Option<i64> {
    return artifacts
        .get_expression_type(span)
        .and_then(TUnion::get_single_literal_int_value);
}

fn entry(first: Option<FirstCheck>, artifacts: &AnalysisArtifacts) -> Iteration {
    let Some(first) = first else {
        return Iteration::MaybeSkipped;
    };
    let (Some(start), Some(bound)) = (
        single_int(artifacts, &first.start),
        single_int(artifacts, &first.bound),
    ) else {
        return Iteration::MaybeSkipped;
    };
    let (left, right) = match first.counter {
        Side::Left => (start, bound),
        Side::Right => (bound, start),
    };
    if !first.comparison.holds(left, right) {
        return Iteration::MaybeSkipped;
    }
    return Iteration::Entered {
        first: Check {
            left,
            comparison: first.comparison,
            right,
        },
    };
}

struct Pending<'ast, 'arena> {
    offset: u32,
    span: Span,
    expression: &'arena Expression<'arena>,
    variable: Option<&'ast [u8]>,
    called: Option<Called>,
    callback: Option<Chunking<'ast, 'arena>>,
    body: Option<Enclosing<'ast, 'arena>>,
    scope: Option<Word>,
}

#[derive(Default)]
struct Scope<'ast, 'arena> {
    referenced: BTreeSet<Vec<u8>>,
    loops: Vec<Pending<'ast, 'arena>>,
    callback: Option<Chunking<'ast, 'arena>>,
    body: Option<Enclosing<'ast, 'arena>>,
}

#[derive(Default)]
struct Loops<'ast, 'arena> {
    scopes: Vec<Scope<'ast, 'arena>>,
    classes: Vec<Option<Word>>,
    found: BTreeMap<u32, Found<'ast, 'arena>>,
    callbacks: BTreeMap<u32, Chunking<'ast, 'arena>>,
}

impl<'ast, 'arena> Loops<'ast, 'arena> {
    fn enter(
        &mut self,
        callback: Option<Chunking<'ast, 'arena>>,
        body: Option<Enclosing<'ast, 'arena>>,
    ) {
        self.scopes.push(Scope {
            callback,
            body,
            ..Scope::default()
        });
    }

    fn leave(&mut self) {
        let Some(scope) = self.scopes.pop() else {
            return;
        };
        for pending in scope.loops {
            let referenced = pending
                .variable
                .as_ref()
                .is_some_and(|variable| return scope.referenced.contains(*variable));
            let aliasing = if referenced {
                Aliasing::Referenced
            } else {
                Aliasing::Unaliased
            };
            self.found.insert(
                pending.offset,
                Found::Foreach(Iterated {
                    span: pending.span,
                    expression: pending.expression,
                    aliasing,
                    called: pending.called,
                    callback: pending.callback,
                    body: pending.body,
                    variable: pending.variable,
                    scope: pending.scope,
                }),
            );
        }
    }

    fn reference(&mut self, name: &[u8]) {
        if let Some(scope) = self.scopes.last_mut() {
            scope.referenced.insert(name.to_vec());
        }
    }
}

fn bare<'e, 'a>(expression: &'e Expression<'a>) -> &'e Expression<'a> {
    return match expression {
        Expression::Parenthesized(inner) => bare(inner.expression),
        _ => expression,
    };
}

fn variable<'a>(expression: &Expression<'a>) -> Option<&'a [u8]> {
    return match bare(expression) {
        Expression::Variable(Variable::Direct(direct)) => Some(direct.name),
        _ => None,
    };
}

fn is_reference(expression: &Expression<'_>) -> bool {
    return match bare(expression) {
        Expression::UnaryPrefix(unary) => unary.operator.is_reference(),
        _ => false,
    };
}

fn initial(initializations: &[&Expression<'_>], name: &[u8], settings: &Settings) -> Option<Span> {
    for initialization in initializations.iter().rev() {
        let Expression::Assignment(assignment) = bare(initialization) else {
            return None;
        };
        if !assignment.operator.is_assign() || !assignment.rhs.is_constant(&settings.version, false)
        {
            return None;
        }
        match variable(assignment.lhs) {
            Some(assigned) if assigned == name => return Some(assignment.rhs.span()),
            Some(_) => {}
            None => return None,
        }
    }
    return None;
}

fn first_check(r#for: &For<'_>, settings: &Settings) -> Option<FirstCheck> {
    let [condition] = r#for.conditions.as_slice() else {
        return None;
    };
    let Expression::Binary(binary) = bare(condition) else {
        return None;
    };
    let comparison = Comparison::of(&binary.operator)?;
    let (name, counter, bound) = match (variable(binary.lhs), variable(binary.rhs)) {
        (Some(name), None) => (name, Side::Left, binary.rhs),
        (None, Some(name)) => (name, Side::Right, binary.lhs),
        (Some(_), Some(_)) | (None, None) => return None,
    };
    if !bound.is_constant(&settings.version, false) {
        return None;
    }
    return Some(FirstCheck {
        start: initial(r#for.initializations.as_slice(), name, settings)?,
        comparison,
        bound: bound.span(),
        counter,
    });
}

fn called_name<'a>(expression: &Expression<'a>) -> Option<&'a [u8]> {
    let (receiver, selector) = match bare(expression) {
        Expression::Call(Call::Method(call)) if is_this(call.object) => (true, &call.method),
        Expression::Call(Call::StaticMethod(call)) => (
            matches!(call.class, Expression::Self_(_) | Expression::Static(_)),
            &call.method,
        ),
        _ => return None,
    };
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) if receiver => Some(identifier.value),
        _ => None,
    };
}

struct Wanted<'w, 'arena> {
    offsets: &'w BTreeSet<u32>,
    settings: &'w Settings,
    names: &'w ResolvedNames<'arena>,
    metadata: &'w CodebaseMetadata,
    file: &'w File,
}

fn class_named(name: &[u8], loops: &mut Loops<'_, '_>) {
    loops.classes.push(Some(ascii_lowercase_word(name)));
}

impl<'ast, 'arena> Walker<'ast, 'arena, Loops<'ast, 'arena>> for Wanted<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, loops: &mut Loops<'ast, 'arena>) {
        class_named(self.names.get(&class.name), loops);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, loops: &mut Loops<'ast, 'arena>) {
        class_named(self.names.get(&used.name), loops);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, loops: &mut Loops<'ast, 'arena>) {
        class_named(self.names.get(&enumeration.name), loops);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        anonymous: &'ast AnonymousClass<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        loops.classes.push(
            self.metadata
                .get_anonymous_class(self.file, anonymous.span())
                .map(|class_like| return class_like.name),
        );
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        loops.classes.pop();
    }

    fn walk_in_for(&self, r#for: &'ast For<'arena>, loops: &mut Loops<'ast, 'arena>) {
        let offset = r#for.span().start.offset;
        if self.offsets.contains(&offset) {
            loops.found.insert(
                offset,
                Found::For(
                    first_check(r#for, self.settings),
                    loops.scopes.last().and_then(|scope| return scope.body),
                    loops.classes.last().copied().flatten(),
                ),
            );
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, loops: &mut Loops<'ast, 'arena>) {
        let offset = foreach.span().start.offset;
        if !self.offsets.contains(&offset) {
            return;
        }
        let called = loops
            .classes
            .last()
            .copied()
            .flatten()
            .zip(called_name(foreach.expression))
            .map(|(scope, name)| {
                return Called {
                    scope,
                    name: ascii_lowercase_word(name),
                };
            });
        let class = loops.classes.last().copied().flatten();
        if let Some(scope) = loops.scopes.last_mut() {
            scope.loops.push(Pending {
                offset,
                span: foreach.expression.span(),
                expression: foreach.expression,
                variable: variable(foreach.expression),
                called,
                callback: scope.callback,
                body: scope.body,
                scope: class,
            });
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, loops: &mut Loops<'ast, 'arena>) {
        if let Some(chunking) = Chunking::of(call, loops.classes.last().copied().flatten()) {
            loops.callbacks.insert(chunking.offset(), chunking);
        }
    }

    fn walk_in_unary_prefix(
        &self,
        unary: &'ast UnaryPrefix<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        if let Some(name) = variable(unary.operand).filter(|_| return unary.operator.is_reference())
        {
            loops.reference(name);
        }
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        if let Some(name) = variable(assignment.lhs).filter(|_| return is_reference(assignment.rhs))
        {
            loops.reference(name);
        }
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.enter(None, Some(Enclosing::Function(function)));
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.leave();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.enter(None, Some(Enclosing::Method(method)));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.leave();
    }

    fn walk_in_property_hook(
        &self,
        _: &'ast PropertyHook<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        loops.enter(None, None);
    }

    fn walk_out_property_hook(
        &self,
        _: &'ast PropertyHook<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        loops.leave();
    }

    fn walk_in_arrow_function(
        &self,
        _: &'ast ArrowFunction<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        loops.enter(None, None);
    }

    fn walk_out_arrow_function(
        &self,
        _: &'ast ArrowFunction<'arena>,
        loops: &mut Loops<'ast, 'arena>,
    ) {
        loops.leave();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, loops: &mut Loops<'ast, 'arena>) {
        let captured: Vec<&[u8]> = closure
            .use_clause
            .iter()
            .flat_map(|clause| return clause.variables.iter())
            .filter(|captured| return captured.ampersand.is_some())
            .map(|captured| return captured.variable.name)
            .collect();
        for name in &captured {
            loops.reference(name);
        }
        let callback = loops.callbacks.get(&closure.span().start.offset).copied();
        loops.enter(callback, Some(Enclosing::Closure(closure)));
        for name in &captured {
            loops.reference(name);
        }
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, loops: &mut Loops<'ast, 'arena>) {
        loops.leave();
    }
}

type Proofs = BTreeMap<FunctionId, Result<(), Unproven>>;
type Answers = (Vec<(u32, Answer)>, BTreeSet<FunctionId>);
type Seeds = BTreeMap<(String, usize), bool>;

struct Asked<'a> {
    seeds: &'a Seeds,
    wanted: &'a RefCell<BTreeSet<(String, usize)>>,
}

struct Bodies<'w> {
    wanted: &'w BTreeSet<u32>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, BTreeMap<u32, &'ast Method<'arena>>> for Bodies<'_> {
    fn walk_in_method(
        &self,
        method: &'ast Method<'arena>,
        found: &mut BTreeMap<u32, &'ast Method<'arena>>,
    ) {
        let offset = method.span().start.offset;
        if self.wanted.contains(&offset) {
            found.insert(offset, method);
        }
    }
}

struct Body {
    id: FunctionId,
    offset: u32,
    ending: Ending,
}

struct EnclosingAt<'ast, 'arena> {
    offset: u32,
    found: Option<Enclosing<'ast, 'arena>>,
}

struct Encloses;

impl<'ast, 'arena> Walker<'ast, 'arena, EnclosingAt<'ast, 'arena>> for Encloses {
    fn walk_in_method(&self, method: &'ast Method<'arena>, state: &mut EnclosingAt<'ast, 'arena>) {
        if inside(method.span(), state.offset) {
            state.found = Some(Enclosing::Method(method));
        }
    }

    fn walk_in_function(
        &self,
        function: &'ast Function<'arena>,
        state: &mut EnclosingAt<'ast, 'arena>,
    ) {
        if inside(function.span(), state.offset) {
            state.found = Some(Enclosing::Function(function));
        }
    }

    fn walk_in_closure(
        &self,
        closure: &'ast Closure<'arena>,
        state: &mut EnclosingAt<'ast, 'arena>,
    ) {
        if inside(closure.span(), state.offset) {
            state.found = Some(Enclosing::Closure(closure));
        }
    }
}

fn enclosing<'ast, 'arena>(
    program: &'ast Program<'arena>,
    offset: u32,
) -> Option<Enclosing<'ast, 'arena>> {
    let mut at = EnclosingAt {
        offset,
        found: None,
    };
    Encloses.walk_program(program, &mut at);
    return at.found;
}

fn calls(callee: &Callee, method: &str) -> bool {
    let member = match callee {
        Callee::Method { receiver, member } if matches!(receiver.link, Link::This) => member,
        Callee::Static {
            class: ClassReference::Own | ClassReference::Late,
            member,
            ..
        } => member,
        _ => return false,
    };
    return matches!(member, Name::Literal(name) if name.eq_ignore_ascii_case(method));
}

impl Index {
    pub fn arguments_non_empty(&self, path: &str, method: &str, parameter: usize) -> Option<bool> {
        let source = self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))?;
        return with_analysis(&self.context(), &source.file, |program, names, analysed| {
            let artifacts = analysed.ok()?;
            let mut sites = Sites::default();
            Collector {
                names,
                codebase: &self.metadata,
                file: &source.file,
            }
            .walk_program(program, &mut sites);
            let mut proven = false;
            for located in &sites.found {
                let Site::Call { callee, .. } = &located.site else {
                    continue;
                };
                if !calls(callee, method) {
                    continue;
                }
                let body = enclosing(program, located.offset)?;
                if !Prover::new(&self.metadata, names, artifacts).argument(
                    body,
                    located.offset,
                    parameter,
                ) {
                    return Some(false);
                }
                proven = true;
            }
            return Some(proven);
        });
    }

    pub fn enum_cases(&self, class: &str) -> Option<Vec<String>> {
        let class_like = self.metadata.get_class_like(class.as_bytes())?;
        if class_like.kind != SymbolKind::Enum {
            return None;
        }
        let mut cases: Vec<String> = class_like
            .enum_cases
            .values()
            .map(|case| return case.name.to_string().to_ascii_lowercase())
            .collect();
        cases.sort();
        return Some(cases);
    }

    pub fn property_enum(&self, class: &str, property: &str) -> Option<(String, Vec<String>)> {
        let union = self.property_union(class, property)?;
        let mut named = Vec::new();
        for atomic in union.types.iter() {
            match atomic {
                TAtomic::Object(TObject::Named(found)) => {
                    named.push(found);
                }
                TAtomic::Null => {}
                _ => return None,
            }
        }
        let [named] = named.as_slice() else {
            return None;
        };
        return self
            .enum_cases(&named.name.to_string())
            .map(|cases| return (named.name.to_string(), cases));
    }

    fn property_union(&self, class: &str, property: &str) -> Option<TUnion> {
        let name = format!("${property}");
        if let Some(declared) = self
            .metadata
            .get_declaring_property(class.as_bytes(), name.as_bytes())
        {
            return declared
                .type_metadata
                .as_ref()
                .map(|metadata| return metadata.type_union.clone());
        }
        return match model_attribute(&self.metadata, word(class.as_bytes()), property) {
            Attribute::Typed(union) => Some(union),
            Attribute::Raw | Attribute::Unknown => None,
        };
    }

    fn method_name(&self, (class, name): FunctionId) -> String {
        let method = self
            .metadata
            .get_declaring_method(class.as_bytes(), name.as_bytes())
            .map_or(name, |function| return function.original_name);
        let class = self
            .metadata
            .class_likes
            .get(&class)
            .map_or(class, |class_like| return class_like.original_name);
        return format!("{class}::{method}");
    }

    fn prove_file(
        &self,
        source: &Source,
        bodies: &[Body],
        proofs: &mut Proofs,
    ) -> Result<(), IterationError> {
        let wanted: BTreeSet<u32> = bodies.iter().map(|body| return body.offset).collect();
        let proven = with_analysis(&self.context(), &source.file, |program, names, analysed| {
            let artifacts = analysed.map_err(|error| {
                return IterationError::Analysis {
                    path: source.path.clone(),
                    error: error.to_string(),
                };
            })?;
            let mut methods = BTreeMap::new();
            Bodies { wanted: &wanted }.walk_program(program, &mut methods);
            return Ok(bodies
                .iter()
                .map(|body| {
                    let method = self.method_name(body.id);
                    let Some(declared) = methods.get(&body.offset) else {
                        return (body.id, Err(Unproven::Unread { method }));
                    };
                    let proof = Prover::new(&self.metadata, names, artifacts)
                        .method(declared, body.ending)
                        .map_err(|gap| {
                            return match gap {
                                Gap::Return(offset) => Unproven::Return {
                                    method,
                                    line: source.file.line_number(offset).saturating_add(1),
                                },
                                Gap::FallsThrough => Unproven::FallsThrough { method },
                            };
                        });
                    return (body.id, proof);
                })
                .collect::<Vec<(FunctionId, Result<(), Unproven>)>>());
        })?;
        proofs.extend(proven);
        return Ok(());
    }

    fn proofs(&self, ids: &BTreeSet<FunctionId>) -> Result<Proofs, IterationError> {
        let mut proofs = Proofs::new();
        let mut by_file: BTreeMap<FileId, Vec<Body>> = BTreeMap::new();
        for &id in ids {
            let method = self.method_name(id);
            let Some(function) = self.metadata.function_likes.get(&id) else {
                proofs.insert(id, Err(Unproven::Unread { method }));
                continue;
            };
            if function.flags.has_yield() {
                proofs.insert(id, Err(Unproven::Generator { method }));
                continue;
            }
            let ending = if function
                .return_type_declaration_metadata
                .as_ref()
                .is_some_and(|declared| return !declared.type_union.is_void())
            {
                Ending::Returns
            } else {
                Ending::MayFallThrough
            };
            by_file
                .entry(function.span.file_id)
                .or_default()
                .push(Body {
                    id,
                    offset: function.span.start.offset,
                    ending,
                });
        }
        let sources: BTreeMap<FileId, &Source> = self
            .sources
            .iter()
            .filter(|source| return by_file.contains_key(&source.file.file_id()))
            .map(|source| return (source.file.file_id(), source))
            .collect();
        for (file, bodies) in &by_file {
            match sources.get(file) {
                Some(source) => self.prove_file(source, bodies, &mut proofs)?,
                None => {
                    for body in bodies {
                        let method = self.method_name(body.id);
                        proofs.insert(body.id, Err(Unproven::Unread { method }));
                    }
                }
            }
        }
        return Ok(proofs);
    }

    fn answered(&self, answers: Vec<(u32, Answer)>, proofs: Option<&Proofs>) -> Vec<TypedLoop> {
        let subtypes = subtypes(&self.metadata);
        return answers
            .into_iter()
            .map(|(offset, answer)| {
                let iteration = match answer {
                    Answer::Known(iteration) => iteration,
                    Answer::Called { called, r#type } => {
                        let ids = callees(&self.metadata, &subtypes, called.scope, called.name);
                        match proofs {
                            Some(proofs) => {
                                self.through_returns(called, r#type, ids.as_ref(), proofs)
                            }
                            None => Iteration::MaybeEmpty {
                                r#type,
                                unproven: None,
                            },
                        }
                    }
                };
                return TypedLoop { offset, iteration };
            })
            .collect();
    }

    fn through_returns(
        &self,
        called: Called,
        r#type: Option<String>,
        ids: Option<&BTreeSet<FunctionId>>,
        proofs: &Proofs,
    ) -> Iteration {
        let Some(ids) = ids else {
            return Iteration::MaybeEmpty {
                r#type,
                unproven: Some(Unproven::Dispatch {
                    method: self.method_name((called.scope, called.name)),
                }),
            };
        };
        let unproven = ids.iter().find_map(|id| {
            return match proofs.get(id) {
                Some(Ok(())) => None,
                Some(Err(unproven)) => Some(unproven.clone()),
                None => Some(Unproven::Unread {
                    method: self.method_name(*id),
                }),
            };
        });
        if let Some(unproven) = unproven {
            return Iteration::MaybeEmpty {
                r#type,
                unproven: Some(unproven),
            };
        }
        return Iteration::Returned {
            methods: ids.iter().map(|id| return self.method_name(*id)).collect(),
        };
    }

    pub fn iterations(
        &self,
        path: &str,
        offsets: &BTreeSet<u32>,
    ) -> Result<Iterations, IterationError> {
        return crate::parallel::analysed(|| return self.proven(path, offsets));
    }

    fn proven(&self, path: &str, offsets: &BTreeSet<u32>) -> Result<Iterations, IterationError> {
        if self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))
            .is_none()
        {
            return Ok(Iterations::NotIndexed);
        }
        let wanted = RefCell::new(BTreeSet::new());
        let empty = Seeds::new();
        let (answers, needed) = self.answers(path, offsets, None, &empty, &wanted)?;
        let mut seeds = Seeds::new();
        for (method, parameter) in wanted.borrow().iter() {
            if self.arguments_non_empty(path, method, *parameter) == Some(true) {
                seeds.insert((method.clone(), *parameter), true);
            }
        }
        if needed.is_empty() && seeds.is_empty() {
            return self.finish(path, offsets, answers, None);
        }
        let proofs = if needed.is_empty() {
            None
        } else {
            Some(self.proofs(&needed)?)
        };
        let (answers, _) = self.answers(
            path,
            offsets,
            proofs.as_ref(),
            &seeds,
            &RefCell::new(BTreeSet::new()),
        )?;
        return self.finish(path, offsets, answers, proofs.as_ref());
    }

    fn finish(
        &self,
        path: &str,
        offsets: &BTreeSet<u32>,
        answers: Vec<(u32, Answer)>,
        proofs: Option<&Proofs>,
    ) -> Result<Iterations, IterationError> {
        let loops = self.answered(answers, proofs);
        let typed: BTreeSet<u32> = loops.iter().map(|typed| return typed.offset).collect();
        if let Some(&offset) = offsets.difference(&typed).next() {
            return Err(IterationError::NoLoop {
                path: path.to_owned(),
                offset,
            });
        }
        return Ok(Iterations::Analysed { loops });
    }

    #[expect(
        clippy::too_many_lines,
        reason = "one walk answers every loop question the file holds"
    )]
    fn answers(
        &self,
        path: &str,
        offsets: &BTreeSet<u32>,
        proofs: Option<&Proofs>,
        seeds: &Seeds,
        wanted: &RefCell<BTreeSet<(String, usize)>>,
    ) -> Result<Answers, IterationError> {
        let Some(source) = self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))
        else {
            return Ok((Vec::new(), BTreeSet::new()));
        };
        let shadowed = self.shadowed_on_relations();
        let subtypes = subtypes(&self.metadata);
        let composing = Composing {
            metadata: &self.metadata,
            subtypes: &subtypes,
            proofs,
            scope: Cell::new(None),
            needed: RefCell::new(BTreeSet::new()),
        };
        let context = self.context();
        let arena = LocalArena::new();
        let analyses = Analyses::new(
            &context,
            &arena,
            self.sources.iter().map(|indexed| return &indexed.file),
        );
        let keys = Keys::new(self, &analyses, self.schema());
        let answers = with_analysis(&context, &source.file, |program, names, analysed| {
            let artifacts = analysed.map_err(|error| {
                return IterationError::Analysis {
                    path: path.to_owned(),
                    error: error.to_string(),
                };
            })?;
            let mut found = Loops::default();
            found.enter(None, None);
            Wanted {
                offsets,
                settings: &self.settings,
                names,
                metadata: &self.metadata,
                file: &source.file,
            }
            .walk_program(program, &mut found);
            found.leave();
            return Ok(found
                .found
                .into_iter()
                .map(|(offset, found)| {
                    let answer = match found {
                        Found::Foreach(iterated) => {
                            let non_empty_slice = sliced_expression(
                                iterated.expression,
                                names,
                                &self.metadata,
                                artifacts,
                            );
                            let proven = non_empty_slice
                                || chunked_expression(
                                    iterated.expression,
                                    names,
                                    &self.metadata,
                                    artifacts,
                                );
                            match (
                                iteration(
                                    artifacts.get_expression_type(&iterated.span),
                                    &iterated,
                                    proven,
                                ),
                                iterated.callback,
                            ) {
                                (
                                    Answer::Known(Iteration::MaybeEmpty { r#type, .. }),
                                    Some(chunking),
                                ) => Answer::Known(
                                    chunking.iteration(
                                        Prover::new(&self.metadata, names, artifacts)
                                            .with_keys(&keys, chunking.class())
                                            .with_composes(&composing),
                                        &shadowed,
                                        offset,
                                        r#type.as_deref(),
                                    ),
                                ),
                                (Answer::Known(Iteration::MaybeEmpty { r#type, .. }), None) => {
                                    composing.at(iterated.scope);
                                    guarded(
                                        &iterated,
                                        offset,
                                        self,
                                        names,
                                        artifacts,
                                        r#type.as_deref(),
                                        Some(&composing),
                                        &Asked { seeds, wanted },
                                    )
                                }
                                (answer, _) => answer,
                            }
                        }
                        Found::For(first, body, scope) => Answer::Known(first.map_or_else(
                            || {
                                composing.at(scope);
                                return probed(
                                    body,
                                    offset,
                                    self,
                                    names,
                                    artifacts,
                                    Some(&composing),
                                );
                            },
                            |first| return entry(Some(first), artifacts),
                        )),
                    };
                    return (offset, answer);
                })
                .collect::<Vec<(u32, Answer)>>());
        })?;
        for (_, answer) in &answers {
            if let Answer::Called { called, .. } = answer
                && let Some(ids) = callees(&self.metadata, &subtypes, called.scope, called.name)
            {
                composing.record(ids);
            }
        }
        return Ok((answers, composing.take()));
    }

    fn shadowed_on_relations(&self) -> BTreeSet<Vec<u8>> {
        return CHUNKING
            .iter()
            .filter(|method| {
                let name = String::from_utf8_lossy(method);
                return self
                    .hooks
                    .registrations()
                    .macros_naming(&name, |mixin| {
                        return self
                            .metadata
                            .get_declaring_method(mixin.as_bytes(), method)
                            .is_some();
                    })
                    .iter()
                    .any(|(holder, _)| {
                        return holder.as_deref().is_none_or(|holder| {
                            return self.metadata.is_instance_of(holder.as_bytes(), RELATION)
                                || self.metadata.is_instance_of(RELATION, holder.as_bytes());
                        });
                    });
            })
            .map(|method| return method.to_ascii_lowercase())
            .collect();
    }
}
