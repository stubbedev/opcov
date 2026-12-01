use std::collections::{BTreeMap, BTreeSet};

use mago_codex::build_synthetic_name;
use mago_database::file::File;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArrowFunction, Assignment, AssignmentOperator, Call, Closure, DirectVariable, Expression,
    ExpressionStatement, Function, FunctionCall, Method, Program, Unset, Variable,
};
use mago_syntax::walker::Walker;
use mago_word::Word;

const EXPOSING: [&[u8]; 4] = [
    b"get_defined_vars",
    b"compact",
    b"extract",
    b"func_get_args",
];

struct Binding {
    closure: Option<Span>,
    at: u32,
    reads: usize,
    contained: usize,
    unset_at: Option<u32>,
}

impl Binding {
    const fn opened(at: u32, closure: Option<Span>) -> Self {
        return Self {
            closure,
            at,
            reads: 0,
            contained: 0,
            unset_at: None,
        };
    }
}

struct Bindings {
    closed: Vec<Binding>,
    current: Binding,
}

impl Default for Bindings {
    fn default() -> Self {
        return Self {
            closed: Vec::new(),
            current: Binding::opened(0, None),
        };
    }
}

#[derive(Default)]
struct Scope {
    variables: BTreeMap<Vec<u8>, Bindings>,
    exposed: Vec<u32>,
}

impl Scope {
    fn current(&mut self, name: &[u8]) -> &mut Binding {
        return &mut self.variables.entry(name.to_vec()).or_default().current;
    }

    fn assign(&mut self, name: &[u8], at: u32, closure: Option<Span>) {
        let bindings = self.variables.entry(name.to_vec()).or_default();
        let previous = std::mem::replace(&mut bindings.current, Binding::opened(at, closure));
        bindings.closed.push(previous);
    }

    fn contained(self) -> Vec<Span> {
        let exposed = self.exposed;
        let mut found = Vec::new();
        for Bindings {
            mut closed,
            current,
        } in self.variables.into_values()
        {
            closed.push(current);
            for (position, binding) in closed.iter().enumerate() {
                let Some(closure) = binding.closure else {
                    continue;
                };
                let next = closed
                    .get(position.saturating_add(1))
                    .map_or(u32::MAX, |next| return next.at);
                let end = binding.unset_at.unwrap_or(next);
                let escapes = exposed
                    .iter()
                    .any(|at| return binding.at < *at && *at < end);
                let only_invoked = binding.reads
                    == binding
                        .contained
                        .saturating_add(usize::from(binding.unset_at.is_some()))
                        .saturating_add(1);
                if only_invoked && !escapes {
                    found.push(closure);
                }
            }
        }
        return found;
    }
}

#[derive(Default)]
struct Collecting {
    scopes: Vec<Scope>,
    found: Vec<Span>,
}

impl Collecting {
    fn scope(&mut self) -> Option<&mut Scope> {
        return self.scopes.last_mut();
    }

    fn enter(&mut self) {
        self.scopes.push(Scope::default());
    }

    fn leave(&mut self) {
        if let Some(scope) = self.scopes.pop() {
            self.found.extend(scope.contained());
        }
    }
}

const fn invoked_variable<'a>(expression: &'a Expression<'_>) -> Option<&'a [u8]> {
    let Expression::Call(Call::Function(FunctionCall { function, .. })) =
        expression.unparenthesized()
    else {
        return None;
    };
    let Expression::Variable(Variable::Direct(variable)) = function else {
        return None;
    };
    return Some(variable.name);
}

const fn is_closure(expression: &Expression<'_>) -> bool {
    return matches!(
        expression,
        Expression::Closure(_) | Expression::ArrowFunction(_)
    );
}

const fn is_destructuring(expression: &Expression<'_>) -> bool {
    return matches!(
        expression,
        Expression::Array(_) | Expression::List(_) | Expression::LegacyArray(_)
    );
}

struct Collector;

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector {
    fn walk_in_program(&self, _: &'ast Program<'arena>, collecting: &mut Collecting) {
        collecting.enter();
    }

    fn walk_out_program(&self, _: &'ast Program<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.enter();
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.enter();
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        if let (Some(scope), Some(uses)) = (collecting.scope(), &closure.use_clause) {
            for used in &uses.variables {
                let binding = scope.current(used.variable.name);
                binding.reads = binding.reads.saturating_add(1);
            }
        }
        collecting.enter();
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, _: &mut Collecting) {}

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        collecting: &mut Collecting,
    ) {
        let Some(scope) = collecting.scope() else {
            return;
        };
        if let Expression::Variable(Variable::Direct(variable)) = assignment.lhs {
            let rhs = assignment.rhs.unparenthesized();
            let closure = (matches!(assignment.operator, AssignmentOperator::Assign(_))
                && is_closure(rhs))
            .then(|| return rhs.span());
            scope.assign(variable.name, assignment.span().start.offset, closure);
        }
        if is_destructuring(assignment.lhs)
            && let Some(invoked) = invoked_variable(assignment.rhs)
        {
            let binding = scope.current(invoked);
            binding.contained = binding.contained.saturating_add(1);
        }
    }

    fn walk_in_statement_expression(
        &self,
        statement: &'ast ExpressionStatement<'arena>,
        collecting: &mut Collecting,
    ) {
        if let (Some(scope), Some(invoked)) =
            (collecting.scope(), invoked_variable(statement.expression))
        {
            let binding = scope.current(invoked);
            binding.contained = binding.contained.saturating_add(1);
        }
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, collecting: &mut Collecting) {
        let Some(scope) = collecting.scope() else {
            return;
        };
        for value in &unset.values {
            if let Expression::Variable(Variable::Direct(variable)) = value {
                scope.current(variable.name).unset_at = Some(unset.span().start.offset);
            }
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, collecting: &mut Collecting) {
        let Expression::Identifier(function) = call.function else {
            return;
        };
        let name = function.value();
        let exposing = EXPOSING
            .iter()
            .any(|exposing| return name.eq_ignore_ascii_case(exposing));
        if exposing && let Some(scope) = collecting.scope() {
            scope.exposed.push(call.span().start.offset);
        }
    }

    fn walk_in_direct_variable(
        &self,
        variable: &'ast DirectVariable<'arena>,
        collecting: &mut Collecting,
    ) {
        if let Some(scope) = collecting.scope() {
            let binding = scope.current(variable.name);
            binding.reads = binding.reads.saturating_add(1);
        }
    }
}

pub(super) fn contained(file: &File, program: &Program<'_>) -> BTreeSet<Word> {
    let mut collecting = Collecting::default();
    Collector.walk_program(program, &mut collecting);
    return collecting
        .found
        .into_iter()
        .map(|span| return build_synthetic_name("closure", file, span))
        .collect();
}
