use std::collections::{BTreeMap, BTreeSet};

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    AnonymousClass, ArrowFunction, Assignment, AssignmentOperator, Block, Class, Closure,
    ClosureUseClause, DirectVariable, Enum, Expression, Function, FunctionCall,
    FunctionLikeParameter, FunctionLikeParameterList, FunctionPartialApplication, Hint,
    IndirectVariable, Interface, MethodCall, MethodPartialApplication, NestedVariable,
    NullSafeMethodCall, NullSafePropertyAccess, Program, PropertyAccess, Trait, Variable,
};
use mago_syntax::walker::Walker;

use crate::syntax::{CLOSURE, function_name};

const VARIABLE_WRITERS: [&[u8]; 2] = [b"extract", b"parse_str"];

#[derive(Debug, Clone, Default)]
pub(super) struct Scope {
    callees: BTreeSet<Vec<u8>>,
    receivers: BTreeMap<Vec<u8>, String>,
}

impl Scope {
    pub(super) fn calls_closure(&self, variable: &[u8]) -> bool {
        return self.callees.contains(variable);
    }

    pub(super) fn receiver(&self, variable: &[u8]) -> Option<&str> {
        return self.receivers.get(variable).map(String::as_str);
    }
}

#[derive(Debug, Clone, Copy)]
pub(super) enum Inherited<'s, 'ast, 'arena> {
    Nothing,
    Used(&'s Scope, Option<&'ast ClosureUseClause<'arena>>),
    Captured(&'s Scope),
}

#[derive(Default)]
struct Scan<'arena> {
    occurrences: BTreeMap<&'arena [u8], usize>,
    called: BTreeMap<&'arena [u8], usize>,
    received: BTreeMap<&'arena [u8], usize>,
    closures: BTreeSet<&'arena [u8]>,
    classes: BTreeMap<&'arena [u8], String>,
    opaque: bool,
}

impl<'arena> Scan<'arena> {
    fn occur(&mut self, name: &'arena [u8]) {
        let count = self.occurrences.entry(name).or_default();
        *count = count.saturating_add(1);
    }

    fn call(&mut self, name: &'arena [u8]) {
        let count = self.called.entry(name).or_default();
        *count = count.saturating_add(1);
    }

    fn receive(&mut self, name: &'arena [u8]) {
        let count = self.received.entry(name).or_default();
        *count = count.saturating_add(1);
    }

    fn only_called(&self, name: &[u8]) -> bool {
        return self.occurrences.get(name) == self.called.get(name);
    }

    fn only_received(&self, name: &[u8]) -> bool {
        return self.occurrences.get(name) == self.received.get(name);
    }
}

const fn receiving<'arena>(object: &Expression<'arena>) -> Option<&'arena [u8]> {
    let Expression::Variable(Variable::Direct(variable)) = object.unparenthesized() else {
        return None;
    };
    return Some(variable.name);
}

struct Scanner;

fn closure_hinted(names: &ResolvedNames<'_>, parameter: &FunctionLikeParameter<'_>) -> bool {
    return parameter.ampersand.is_none()
        && parameter.ellipsis.is_none()
        && parameter
            .hint
            .as_ref()
            .is_some_and(|hint| return closure_typed(names, hint));
}

fn closure_typed(names: &ResolvedNames<'_>, hint: &Hint<'_>) -> bool {
    return match hint {
        Hint::Identifier(identifier) => names
            .get(identifier)
            .eq_ignore_ascii_case(CLOSURE.as_bytes()),
        Hint::Nullable(nullable) => closure_typed(names, nullable.hint),
        Hint::Parenthesized(parenthesized) => closure_typed(names, parenthesized.hint),
        Hint::Union(union) => {
            closure_or_null(names, union.left) && closure_or_null(names, union.right)
        }
        Hint::Intersection(intersection) => {
            closure_typed(names, intersection.left) || closure_typed(names, intersection.right)
        }
        _ => false,
    };
}

fn hinted_class(
    names: &ResolvedNames<'_>,
    parameter: &FunctionLikeParameter<'_>,
) -> Option<String> {
    if parameter.ampersand.is_some() || parameter.ellipsis.is_some() {
        return None;
    }
    let mut hint = parameter.hint.as_ref()?;
    loop {
        hint = match hint {
            Hint::Identifier(identifier) => {
                return Some(String::from_utf8_lossy(names.get(identifier)).into_owned());
            }
            Hint::Nullable(nullable) => nullable.hint,
            Hint::Parenthesized(parenthesized) => parenthesized.hint,
            _ => return None,
        };
    }
}

fn closure_or_null(names: &ResolvedNames<'_>, hint: &Hint<'_>) -> bool {
    return matches!(hint, Hint::Null(_)) || closure_typed(names, hint);
}

fn writes_variables(function: &Expression<'_>) -> bool {
    return function_name(function).is_some_and(|name| {
        return VARIABLE_WRITERS
            .iter()
            .any(|writer| return name.eq_ignore_ascii_case(writer));
    });
}

impl<'ast, 'arena> Walker<'ast, 'arena, Scan<'arena>> for Scanner {
    fn walk_in_direct_variable(
        &self,
        variable: &'ast DirectVariable<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        scan.occur(variable.name);
    }

    fn walk_in_indirect_variable(
        &self,
        _: &'ast IndirectVariable<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        scan.opaque = true;
    }

    fn walk_in_nested_variable(&self, _: &'ast NestedVariable<'arena>, scan: &mut Scan<'arena>) {
        scan.opaque = true;
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, scan: &mut Scan<'arena>) {
        if let Expression::Variable(Variable::Direct(variable)) = call.function.unparenthesized() {
            scan.call(variable.name);
        }
        if writes_variables(call.function) {
            scan.opaque = true;
        }
    }

    fn walk_in_function_partial_application(
        &self,
        partial: &'ast FunctionPartialApplication<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        if let Expression::Variable(Variable::Direct(variable)) = partial.function.unparenthesized()
        {
            scan.call(variable.name);
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, scan: &mut Scan<'arena>) {
        if let Some(name) = receiving(call.object) {
            scan.receive(name);
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        if let Some(name) = receiving(call.object) {
            scan.receive(name);
        }
    }

    fn walk_in_property_access(
        &self,
        access: &'ast PropertyAccess<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        if let Some(name) = receiving(access.object) {
            scan.receive(name);
        }
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        if let Some(name) = receiving(access.object) {
            scan.receive(name);
        }
    }

    fn walk_in_method_partial_application(
        &self,
        partial: &'ast MethodPartialApplication<'arena>,
        scan: &mut Scan<'arena>,
    ) {
        if let Some(name) = receiving(partial.object) {
            scan.receive(name);
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, scan: &mut Scan<'arena>) {
        let (AssignmentOperator::Assign(_), Expression::Variable(Variable::Direct(variable))) =
            (&assignment.operator, assignment.lhs)
        else {
            return;
        };
        if matches!(
            assignment.rhs.unparenthesized(),
            Expression::Closure(_)
                | Expression::ArrowFunction(_)
                | Expression::PartialApplication(_)
        ) {
            scan.call(variable.name);
            scan.closures.insert(variable.name);
        }
    }

    fn walk_closure(&self, closure: &'ast Closure<'arena>, scan: &mut Scan<'arena>) {
        for used in closure
            .use_clause
            .iter()
            .flat_map(|clause| return clause.variables.iter())
        {
            scan.occur(used.variable.name);
            if used.ampersand.is_none() {
                scan.call(used.variable.name);
            }
        }
    }

    fn walk_arrow_function(&self, _: &'ast ArrowFunction<'arena>, _: &mut Scan<'arena>) {}

    fn walk_function(&self, _: &'ast Function<'arena>, _: &mut Scan<'arena>) {}

    fn walk_class(&self, _: &'ast Class<'arena>, _: &mut Scan<'arena>) {}

    fn walk_interface(&self, _: &'ast Interface<'arena>, _: &mut Scan<'arena>) {}

    fn walk_trait(&self, _: &'ast Trait<'arena>, _: &mut Scan<'arena>) {}

    fn walk_enum(&self, _: &'ast Enum<'arena>, _: &mut Scan<'arena>) {}

    fn walk_anonymous_class(&self, class: &'ast AnonymousClass<'arena>, scan: &mut Scan<'arena>) {
        if let Some(arguments) = &class.argument_list {
            self.walk_partial_argument_list(arguments, scan);
        }
    }
}

#[derive(Debug, Clone, Copy)]
pub(super) enum Scoped<'ast, 'arena> {
    Program(&'ast Program<'arena>),
    Block(&'ast Block<'arena>),
    Expression(&'ast Expression<'arena>),
}

pub(super) fn scope<'ast, 'arena>(
    names: &ResolvedNames<'arena>,
    parameters: Option<&'ast FunctionLikeParameterList<'arena>>,
    inherited: Inherited<'_, 'ast, 'arena>,
    scoped: Scoped<'ast, 'arena>,
) -> Scope {
    let mut scan = Scan::default();
    let mut own = BTreeSet::new();
    for parameter in parameters
        .iter()
        .flat_map(|list| return list.parameters.iter())
    {
        let name = parameter.variable.name;
        own.insert(name);
        scan.occur(name);
        if closure_hinted(names, parameter) {
            scan.call(name);
            scan.closures.insert(name);
        }
        if let Some(class) = hinted_class(names, parameter) {
            scan.receive(name);
            scan.classes.insert(name, class);
        }
    }
    if let Inherited::Used(outer, Some(clause)) = inherited {
        for used in &clause.variables {
            let name = used.variable.name;
            scan.occur(name);
            if used.ampersand.is_some() {
                continue;
            }
            if outer.calls_closure(name) {
                scan.call(name);
                scan.closures.insert(name);
            }
            if let Some(class) = outer.receiver(name) {
                scan.receive(name);
                scan.classes.insert(name, class.to_owned());
            }
        }
    }
    match scoped {
        Scoped::Program(program) => {
            for statement in &program.statements {
                Scanner.walk_statement(statement, &mut scan);
            }
        }
        Scoped::Block(block) => Scanner.walk_block(block, &mut scan),
        Scoped::Expression(expression) => Scanner.walk_expression(expression, &mut scan),
    }
    if scan.opaque {
        return Scope::default();
    }
    let captured = match inherited {
        Inherited::Captured(outer) => Some(outer),
        Inherited::Nothing | Inherited::Used(..) => None,
    };
    let callees = scan
        .occurrences
        .keys()
        .filter(|name| {
            let bound = scan.closures.contains(*name)
                || captured.is_some_and(|outer| {
                    return !own.contains(*name) && outer.calls_closure(name);
                });
            return bound && scan.only_called(name);
        })
        .map(|name| return name.to_vec())
        .collect();
    let receivers = scan
        .occurrences
        .keys()
        .filter(|name| return scan.only_received(name))
        .filter_map(|name| {
            let class = scan.classes.get(name).cloned().or_else(|| {
                return captured
                    .filter(|_| return !own.contains(*name))
                    .and_then(|outer| return outer.receiver(name).map(str::to_owned));
            })?;
            return Some((name.to_vec(), class));
        })
        .collect();
    return Scope { callees, receivers };
}
