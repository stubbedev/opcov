use std::collections::{BTreeMap, BTreeSet};
use std::fmt;

use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::union::TUnion;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArrowFunction, Assignment, Closure, Expression, Foreach, Function, Method, PropertyHook,
    UnaryPrefix, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::analysis::with_analysis;
use crate::index::Index;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "iterable")]
pub enum Iteration {
    NonEmpty { r#type: String },
    MaybeEmpty { r#type: Option<String> },
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TypedForeach {
    pub offset: u32,
    pub iteration: Iteration,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "file")]
pub enum Iterations {
    NotIndexed,
    Analysed { loops: Vec<TypedForeach> },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum IterationError {
    Analysis { path: String, error: String },
    NoForeach { path: String, offset: u32 },
}

impl fmt::Display for IterationError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Analysis { path, error } => write!(
                formatter,
                "cannot type the foreach loops of {path}: the analyzer failed: {error}"
            ),
            Self::NoForeach { path, offset } => write!(
                formatter,
                "cannot type the foreach loop at byte {offset} of {path}: the indexed copy of the file has no foreach there"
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
    found: BTreeMap<u32, Iterated>,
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
                Iterated {
                    span: pending.span,
                    aliasing,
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

fn variable<'a>(expression: &Expression<'a>) -> Option<&'a [u8]> {
    return match expression {
        Expression::Parenthesized(inner) => variable(inner.expression),
        Expression::Variable(Variable::Direct(direct)) => Some(direct.name),
        _ => None,
    };
}

fn is_reference(expression: &Expression<'_>) -> bool {
    return match expression {
        Expression::Parenthesized(inner) => is_reference(inner.expression),
        Expression::UnaryPrefix(unary) => unary.operator.is_reference(),
        _ => false,
    };
}

struct Wanted<'w>(&'w BTreeSet<u32>);

impl<'ast, 'arena> Walker<'ast, 'arena, Loops> for Wanted<'_> {
    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, loops: &mut Loops) {
        let offset = foreach.span().start.offset;
        if !self.0.contains(&offset) {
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
            Wanted(offsets).walk_program(program, &mut found);
            found.leave();
            return Ok(found
                .found
                .into_iter()
                .map(|(offset, iterated)| {
                    let union = artifacts.get_expression_type(&iterated.span);
                    return TypedForeach {
                        offset,
                        iteration: iteration(union, iterated.aliasing),
                    };
                })
                .collect::<Vec<TypedForeach>>());
        })?;
        let typed: BTreeSet<u32> = loops.iter().map(|typed| return typed.offset).collect();
        if let Some(&offset) = offsets.difference(&typed).next() {
            return Err(IterationError::NoForeach {
                path: path.to_owned(),
                offset,
            });
        }
        return Ok(Iterations::Analysed { loops });
    }
}
