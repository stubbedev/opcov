use std::collections::BTreeSet;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::node::Node;
use mago_syntax::cst::{
    Access, ArrayAccess, Assignment, Expression, Foreach, Function, Method, Program, PropertyHook,
    Variable,
};
use mago_syntax::walker::Walker;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Root<'arena> {
    Variable(&'arena [u8]),
    Static,
}

enum Source<'ast, 'arena> {
    Destructured,
    Read(&'ast Expression<'arena>),
}

struct Assigned<'ast, 'arena> {
    roots: Vec<Root<'arena>>,
    source: Source<'ast, 'arena>,
}

struct Scope<'ast, 'arena> {
    span: Span,
    assigned: Vec<Assigned<'ast, 'arena>>,
}

struct Collected<'ast, 'arena> {
    open: Vec<usize>,
    scopes: Vec<Scope<'ast, 'arena>>,
}

impl<'ast, 'arena> Collected<'ast, 'arena> {
    fn enter(&mut self, span: Span) {
        self.open.push(self.scopes.len());
        self.scopes.push(Scope {
            span,
            assigned: Vec::new(),
        });
    }

    fn leave(&mut self) {
        self.open.pop();
    }

    fn assign(&mut self, assigned: Assigned<'ast, 'arena>) {
        if let Some(scope) = self
            .open
            .last()
            .and_then(|&position| return self.scopes.get_mut(position))
        {
            scope.assigned.push(assigned);
        }
    }
}

fn root<'arena>(target: &Expression<'arena>) -> Option<Root<'arena>> {
    return match target.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => Some(Root::Variable(variable.name)),
        Expression::ArrayAccess(access) => root(access.array),
        Expression::ArrayAppend(append) => root(append.array),
        Expression::Access(Access::Property(access)) => root(access.object),
        Expression::Access(Access::NullSafeProperty(access)) => root(access.object),
        Expression::Access(Access::StaticProperty(_)) => Some(Root::Static),
        _ => None,
    };
}

fn named<'arena>(node: Node<'_, 'arena>, found: &mut Vec<Root<'arena>>) {
    if let Node::DirectVariable(variable) = node {
        found.push(Root::Variable(variable.name));
    }
    node.visit_children(|child| named(child, found));
}

fn destructured<'arena>(target: &Expression<'arena>) -> Option<Vec<Root<'arena>>> {
    if !matches!(
        target.unparenthesized(),
        Expression::Array(_) | Expression::List(_)
    ) {
        return None;
    }
    let mut found = Vec::new();
    named(Node::Expression(target), &mut found);
    return Some(found);
}

struct Collector;

impl<'ast, 'arena> Walker<'ast, 'arena, Collected<'ast, 'arena>> for Collector {
    fn walk_in_function(
        &self,
        function: &'ast Function<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter(function.span());
    }

    fn walk_out_function(
        &self,
        _: &'ast Function<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.leave();
    }

    fn walk_in_method(
        &self,
        method: &'ast Method<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter(method.span());
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.leave();
    }

    fn walk_in_property_hook(
        &self,
        hook: &'ast PropertyHook<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter(hook.span());
    }

    fn walk_out_property_hook(
        &self,
        _: &'ast PropertyHook<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.leave();
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if let Some(roots) = destructured(assignment.lhs) {
            collected.assign(Assigned {
                roots,
                source: Source::Destructured,
            });
        } else if let Some(root) = root(assignment.lhs) {
            collected.assign(Assigned {
                roots: vec![root],
                source: Source::Read(assignment.rhs),
            });
        }
    }

    fn walk_in_foreach(
        &self,
        foreach: &'ast Foreach<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if let Some(roots) = destructured(foreach.target.value()) {
            collected.assign(Assigned {
                roots,
                source: Source::Destructured,
            });
        }
    }
}

fn present(artifacts: &AnalysisArtifacts, access: &ArrayAccess<'_>) -> bool {
    let (Some(array), Some(index)) = (
        artifacts.get_expression_type(access.array),
        artifacts.get_expression_type(access.index),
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
            let required = match (atomic, &key) {
                (TAtomic::Array(TArray::Keyed(keyed)), _) => keyed
                    .known_items
                    .as_deref()
                    .and_then(|items| return items.get(&key))
                    .map(|(optional, _)| return !optional),
                (TAtomic::Array(TArray::List(list)), ArrayKey::Integer(position)) => {
                    usize::try_from(*position).ok().and_then(|position| {
                        return list
                            .known_elements
                            .as_deref()
                            .and_then(|elements| return elements.get(&position))
                            .map(|(optional, _)| return !optional);
                    })
                }
                _ => None,
            };
            return required == Some(true);
        });
}

pub(crate) struct Lookups<'a, 'arena> {
    artifacts: &'a AnalysisArtifacts,
    scopes: Vec<(Span, BTreeSet<Root<'arena>>)>,
}

impl<'a, 'arena> Lookups<'a, 'arena> {
    pub(crate) fn of(program: &Program<'arena>, artifacts: &'a AnalysisArtifacts) -> Self {
        let mut collected = Collected {
            open: Vec::new(),
            scopes: Vec::new(),
        };
        collected.enter(program.span());
        Collector.walk_program(program, &mut collected);
        let mut lookups = Self {
            artifacts,
            scopes: Vec::with_capacity(collected.scopes.len()),
        };
        for scope in &collected.scopes {
            let tainted = lookups.tainted(&scope.assigned);
            lookups.scopes.push((scope.span, tainted));
        }
        return lookups;
    }

    fn tainted(&self, assigned: &[Assigned<'_, 'arena>]) -> BTreeSet<Root<'arena>> {
        let mut tainted = BTreeSet::new();
        loop {
            let before = tainted.len();
            for assignment in assigned {
                let reads_missing = match assignment.source {
                    Source::Destructured => true,
                    Source::Read(source) => self.reads(Node::Expression(source), &tainted),
                };
                if reads_missing {
                    tainted.extend(assignment.roots.iter().copied());
                }
            }
            if tainted.len() == before {
                return tainted;
            }
        }
    }

    fn reads(&self, node: Node<'_, 'arena>, tainted: &BTreeSet<Root<'arena>>) -> bool {
        let here = match node {
            Node::ArrayAccess(access) => !present(self.artifacts, access),
            Node::DirectVariable(variable) => tainted.contains(&Root::Variable(variable.name)),
            Node::StaticPropertyAccess(_) => tainted.contains(&Root::Static),
            _ => false,
        };
        if here {
            return true;
        }
        let mut found = false;
        node.visit_children(|child| {
            found = found || self.reads(child, tainted);
        });
        return found;
    }

    pub(crate) fn may_miss(&self, expression: &Expression<'arena>) -> bool {
        let span = expression.span();
        let Some((_, tainted)) = self.scopes.iter().rev().find(|(scope, _)| {
            return scope.start.offset <= span.start.offset && span.end.offset <= scope.end.offset;
        }) else {
            return true;
        };
        return self.reads(Node::Expression(expression), tainted);
    }
}
