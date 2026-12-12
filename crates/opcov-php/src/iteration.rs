use std::collections::{BTreeMap, BTreeSet};
use std::fmt;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::union::TUnion;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArrowFunction, Assignment, BinaryOperator, Closure, Expression, For, Foreach, Function, Method,
    PropertyHook, UnaryPrefix, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::analysis::with_analysis;
use crate::index::Index;
use crate::stubs::promises_items;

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
    NonEmpty { r#type: String },
    MaybeEmpty { r#type: Option<String> },
    Entered { first: Check },
    MaybeSkipped,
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

fn non_empty(metadata: &CodebaseMetadata, union: &TUnion) -> bool {
    return !union.types.is_empty()
        && union.types.iter().all(|atomic| {
            return match atomic {
                TAtomic::Array(array) => array.is_truthy(),
                TAtomic::Object(TObject::Named(named)) => promises_items(metadata, named),
                _ => false,
            };
        });
}

fn required_key(artifacts: &AnalysisArtifacts, array: Span, index: Span) -> bool {
    let (Some(array), Some(index)) = (
        artifacts.get_expression_type(&array),
        artifacts.get_expression_type(&index),
    ) else {
        return false;
    };
    let key = if let Some(key) = index.get_single_literal_int_value() {
        ArrayKey::Integer(key)
    } else if let Some(key) = index.get_single_literal_string_value() {
        ArrayKey::String(key.into())
    } else {
        return false;
    };
    return !array.types.is_empty()
        && array.types.iter().all(|atomic| {
            let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
                return false;
            };
            return keyed
                .known_items
                .as_deref()
                .and_then(|items| return items.get(&key))
                .is_some_and(|(optional, _)| return !optional);
        });
}

fn bounds(union: &TUnion) -> Option<(Option<i64>, Option<i64>)> {
    let mut found: Option<(Option<i64>, Option<i64>)> = None;
    for atomic in union.types.iter() {
        let TAtomic::Scalar(TScalar::Integer(integer)) = atomic else {
            return None;
        };
        let (low, high) = integer.get_bounds();
        found = Some(found.map_or((low, high), |(seen_low, seen_high)| {
            return (
                seen_low
                    .zip(low)
                    .map(|(left, right)| return left.min(right)),
                seen_high
                    .zip(high)
                    .map(|(left, right)| return left.max(right)),
            );
        }));
    }
    return found;
}

fn always(comparison: Comparison, start: i64, bound: (Option<i64>, Option<i64>)) -> Option<i64> {
    let (low, high) = bound;
    return match comparison {
        Comparison::Less => low.filter(|low| return start < *low),
        Comparison::AtMost => low.filter(|low| return start <= *low),
        Comparison::Greater => high.filter(|high| return start > *high),
        Comparison::AtLeast => high.filter(|high| return start >= *high),
        Comparison::Equal | Comparison::Identical => {
            low.filter(|low| return Some(*low) == high && start == *low)
        }
        Comparison::NotEqual | Comparison::NotIdentical => low
            .zip(high)
            .filter(|(low, high)| return start < *low || start > *high)
            .map(|(low, _)| return low),
    };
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

impl FirstCheck {
    fn entered(self, artifacts: &AnalysisArtifacts) -> Option<Check> {
        let start = artifacts
            .get_expression_type(&self.start)
            .and_then(TUnion::get_single_literal_int_value)?;
        let bound = bounds(artifacts.get_expression_type(&self.bound)?)?;
        let comparison = match self.counter {
            Side::Left => self.comparison,
            Side::Right => self.comparison.flip(),
        };
        let reached = always(comparison, start, bound)?;
        return Some(match self.counter {
            Side::Left => Check {
                left: start,
                comparison: self.comparison,
                right: reached,
            },
            Side::Right => Check {
                left: reached,
                comparison: self.comparison,
                right: start,
            },
        });
    }
}

#[derive(Debug, Clone)]
enum Found {
    Foreach {
        span: Span,
        aliased: bool,
        looked_up: Option<(Span, Span)>,
    },
    For(Option<FirstCheck>),
}

struct Pending {
    offset: u32,
    span: Span,
    variable: Option<Vec<u8>>,
    looked_up: Option<(Span, Span)>,
}

#[derive(Default)]
struct Scope {
    referenced: BTreeSet<Vec<u8>>,
    loops: Vec<Pending>,
}

#[derive(Default)]
struct Loops {
    scopes: Vec<Scope>,
    found: BTreeMap<u32, Found>,
}

impl Loops {
    fn enter(&mut self) {
        self.scopes.push(Scope::default());
    }

    fn leave(&mut self) {
        let Some(scope) = self.scopes.pop() else {
            return;
        };
        for pending in scope.loops {
            let aliased = pending
                .variable
                .as_ref()
                .is_some_and(|variable| return scope.referenced.contains(variable));
            self.found.insert(
                pending.offset,
                Found::Foreach {
                    span: pending.span,
                    aliased,
                    looked_up: pending.looked_up,
                },
            );
        }
    }

    fn reference(&mut self, name: &[u8]) {
        if let Some(scope) = self.scopes.last_mut() {
            scope.referenced.insert(name.to_vec());
        }
    }
}

const fn variable<'a>(expression: &Expression<'a>) -> Option<&'a [u8]> {
    return match expression.unparenthesized() {
        Expression::Variable(Variable::Direct(direct)) => Some(direct.name),
        _ => None,
    };
}

const fn is_reference(expression: &Expression<'_>) -> bool {
    return match expression.unparenthesized() {
        Expression::UnaryPrefix(unary) => unary.operator.is_reference(),
        _ => false,
    };
}

fn initial(initializations: &[&Expression<'_>], name: &[u8], settings: &Settings) -> Option<Span> {
    for initialization in initializations.iter().rev() {
        let Expression::Assignment(assignment) = initialization.unparenthesized() else {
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
    let Expression::Binary(binary) = condition.unparenthesized() else {
        return None;
    };
    let comparison = Comparison::of(&binary.operator)?;
    let (name, counter, bound) = match (variable(binary.lhs), variable(binary.rhs)) {
        (Some(name), None) => (name, Side::Left, binary.rhs),
        (None, Some(name)) => (name, Side::Right, binary.lhs),
        (Some(_), Some(_)) | (None, None) => return None,
    };
    return Some(FirstCheck {
        start: initial(r#for.initializations.as_slice(), name, settings)?,
        comparison,
        bound: bound.span(),
        counter,
    });
}

struct Wanted<'w> {
    offsets: &'w BTreeSet<u32>,
    settings: &'w Settings,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Loops> for Wanted<'_> {
    fn walk_in_for(&self, r#for: &'ast For<'arena>, loops: &mut Loops) {
        let offset = r#for.span().start.offset;
        if self.offsets.contains(&offset) {
            loops
                .found
                .insert(offset, Found::For(first_check(r#for, self.settings)));
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, loops: &mut Loops) {
        let offset = foreach.span().start.offset;
        if !self.offsets.contains(&offset) {
            return;
        }
        if let Some(scope) = loops.scopes.last_mut() {
            let looked_up = match foreach.expression.unparenthesized() {
                Expression::ArrayAccess(access) => Some((access.array.span(), access.index.span())),
                _ => None,
            };
            scope.loops.push(Pending {
                offset,
                span: foreach.expression.span(),
                variable: variable(foreach.expression).map(<[u8]>::to_vec),
                looked_up,
            });
        }
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, loops: &mut Loops) {
        if unary.operator.is_reference()
            && let Some(name) = variable(unary.operand)
        {
            loops.reference(name);
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, loops: &mut Loops) {
        if is_reference(assignment.rhs)
            && let Some(name) = variable(assignment.lhs)
        {
            loops.reference(name);
        }
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, loops: &mut Loops) {
        loops.enter();
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, loops: &mut Loops) {
        loops.leave();
    }

    fn walk_in_method(&self, _: &'ast Method<'arena>, loops: &mut Loops) {
        loops.enter();
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, loops: &mut Loops) {
        loops.leave();
    }

    fn walk_in_property_hook(&self, _: &'ast PropertyHook<'arena>, loops: &mut Loops) {
        loops.enter();
    }

    fn walk_out_property_hook(&self, _: &'ast PropertyHook<'arena>, loops: &mut Loops) {
        loops.leave();
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, loops: &mut Loops) {
        loops.enter();
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, loops: &mut Loops) {
        loops.leave();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, loops: &mut Loops) {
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
        loops.enter();
        for name in &captured {
            loops.reference(name);
        }
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, loops: &mut Loops) {
        loops.leave();
    }
}

fn iteration(
    found: &Found,
    metadata: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
) -> Iteration {
    return match found {
        Found::Foreach {
            span,
            aliased,
            looked_up,
        } => {
            let typed = artifacts.get_expression_type(span);
            let r#type = typed.map(|union| return union.get_id().to_string());
            let present = looked_up.is_none_or(|(array, index)| {
                return required_key(artifacts, array, index);
            });
            match (typed, r#type) {
                (Some(union), Some(r#type))
                    if !aliased && present && non_empty(metadata, union) =>
                {
                    Iteration::NonEmpty { r#type }
                }
                (_, r#type) => Iteration::MaybeEmpty { r#type },
            }
        }
        Found::For(first) => first
            .and_then(|first| return first.entered(artifacts))
            .map_or(Iteration::MaybeSkipped, |first| {
                return Iteration::Entered { first };
            }),
    };
}

impl Index {
    pub fn iterations(
        &self,
        path: &str,
        offsets: &BTreeSet<u32>,
    ) -> Result<Iterations, IterationError> {
        let Some(source) = self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))
        else {
            return Ok(Iterations::NotIndexed);
        };
        let loops = with_analysis(&self.context(), &source.file, |program, _, analysed| {
            let artifacts = analysed.map_err(|error| {
                return IterationError::Analysis {
                    path: path.to_owned(),
                    error: error.to_string(),
                };
            })?;
            let mut loops = Loops::default();
            loops.enter();
            Wanted {
                offsets,
                settings: &self.settings,
            }
            .walk_program(program, &mut loops);
            loops.leave();
            return Ok(loops
                .found
                .iter()
                .map(|(offset, found)| {
                    return TypedLoop {
                        offset: *offset,
                        iteration: iteration(found, &self.metadata, artifacts),
                    };
                })
                .collect::<Vec<TypedLoop>>());
        })?;
        let typed: BTreeSet<u32> = loops.iter().map(|typed| return typed.offset).collect();
        if let Some(&offset) = offsets.difference(&typed).next() {
            return Err(IterationError::NoLoop {
                path: path.to_owned(),
                offset,
            });
        }
        return Ok(Iterations::Analysed { loops });
    }
}
