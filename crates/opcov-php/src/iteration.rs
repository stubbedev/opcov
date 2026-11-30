use std::collections::{BTreeMap, BTreeSet};
use std::fmt;

use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::union::TUnion;
use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_analyzer::settings::Settings;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArrowFunction, Assignment, BinaryOperator, Closure, Expression, For, Foreach, Function, Method,
    PropertyHook, UnaryPrefix, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::analysis::with_analysis;
use crate::index::Index;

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
            BinaryOperator::NotEqual(_) | BinaryOperator::AngledNotEqual(_) => {
                Some(Self::NotEqual)
            }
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

fn non_empty(union: &TUnion) -> bool {
    return !union.types.is_empty()
        && union.types.iter().all(|atomic| {
            return matches!(atomic, TAtomic::Array(array) if array.is_truthy());
        });
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Aliasing {
    Unaliased,
    Referenced,
}

#[derive(Debug, Clone, Copy)]
struct Iterated {
    span: Span,
    aliasing: Aliasing,
}

fn iteration(iterated: Option<&TUnion>, aliasing: Aliasing) -> Iteration {
    let Some(union) = iterated else {
        return Iteration::MaybeEmpty { r#type: None };
    };
    let r#type = union.get_id().to_string();
    if aliasing == Aliasing::Unaliased && non_empty(union) {
        return Iteration::NonEmpty { r#type };
    }
    return Iteration::MaybeEmpty {
        r#type: Some(r#type),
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

#[derive(Debug, Clone, Copy)]
enum Found {
    Foreach(Iterated),
    For(Option<FirstCheck>),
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

struct Pending {
    offset: u32,
    span: Span,
    variable: Option<Vec<u8>>,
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
            let referenced = pending
                .variable
                .as_ref()
                .is_some_and(|variable| return scope.referenced.contains(variable));
            let aliasing = if referenced {
                Aliasing::Referenced
            } else {
                Aliasing::Unaliased
            };
            self.found.insert(
                pending.offset,
                Found::Foreach(Iterated {
                    span: pending.span,
                    aliasing,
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

fn initial(
    initializations: &[&Expression<'_>],
    name: &[u8],
    settings: &Settings,
) -> Option<Span> {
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
            scope.loops.push(Pending {
                offset,
                span: foreach.expression.span(),
                variable: variable(foreach.expression).map(<[u8]>::to_vec),
            });
        }
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, loops: &mut Loops) {
        if let Some(name) = variable(unary.operand).filter(|_| return unary.operator.is_reference())
        {
            loops.reference(name);
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, loops: &mut Loops) {
        if let Some(name) = variable(assignment.lhs).filter(|_| return is_reference(assignment.rhs))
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
            let mut found = Loops::default();
            found.enter();
            Wanted {
                offsets,
                settings: &self.settings,
            }
            .walk_program(program, &mut found);
            found.leave();
            return Ok(found
                .found
                .into_iter()
                .map(|(offset, found)| {
                    let iteration = match found {
                        Found::Foreach(iterated) => iteration(
                            artifacts.get_expression_type(&iterated.span),
                            iterated.aliasing,
                        ),
                        Found::For(first) => entry(first, artifacts),
                    };
                    return TypedLoop { offset, iteration };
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
