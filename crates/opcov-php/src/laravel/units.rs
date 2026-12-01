use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, ArgumentList, ArrayElement, ArrowFunction, Assignment,
    AssignmentOperator, Binary, Call, Class, ClassLikeMemberSelector, Closure,
    ClosureUseClauseVariable, Conditional, DoWhile, Enum, Expression, ExpressionStatement, For,
    Foreach, ForeachTarget, Function, FunctionLikeParameter, Global, If, IfBody, Interface, Match,
    Method, MethodBody, MethodCall, NullSafeMethodCall, Return, Static, StaticItem,
    StaticMethodCall, Switch, Trait, Try, TryCatchClause, UnaryPostfix, UnaryPrefix,
    UnaryPrefixOperator, Variable, While,
};
use mago_syntax::walker::Walker;

use super::container::{branches, opens_branch};
use super::values::Member;
use crate::inferred::ByReference;
use crate::syntax::{Slot, argument_value, is_this};

const PUSHES: [&str; 2] = ["array_push", "array_unshift"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Registering {
    Listen,
    Subscribe,
    DisableDiscovery,
    SetDiscoveryPaths,
    AddDiscoveryPaths,
    Configure,
    WithEvents,
    GuessClassNames,
    Give,
}

const REGISTERING: [(&str, Registering); 11] = [
    ("listen", Registering::Listen),
    ("subscribe", Registering::Subscribe),
    ("disableEventDiscovery", Registering::DisableDiscovery),
    ("setEventDiscoveryPaths", Registering::SetDiscoveryPaths),
    ("addEventDiscoveryPaths", Registering::AddDiscoveryPaths),
    ("configure", Registering::Configure),
    ("withEvents", Registering::WithEvents),
    ("guessClassNamesUsing", Registering::GuessClassNames),
    ("give", Registering::Give),
    ("giveTagged", Registering::Give),
    ("giveConfig", Registering::Give),
];

fn registered(name: &[u8]) -> Option<Registering> {
    return REGISTERING
        .iter()
        .find(|(candidate, _)| return candidate.as_bytes().eq_ignore_ascii_case(name))
        .map(|(_, registering)| return *registering);
}

pub(crate) fn registering(name: &[u8]) -> Option<Registering> {
    return registered(name).filter(|registering| return *registering != Registering::Give);
}

#[derive(Debug, Clone, Copy)]
pub(crate) enum Receiver<'ast, 'arena> {
    Object(&'ast Expression<'arena>),
    Class(&'ast Expression<'arena>),
}

#[derive(Debug, Clone, Copy)]
pub(crate) struct Registration<'ast, 'arena> {
    pub(crate) receiver: Receiver<'ast, 'arena>,
    pub(crate) registering: Registering,
    pub(crate) arguments: &'ast ArgumentList<'arena>,
    pub(crate) call: Span,
}

#[derive(Debug, Clone, Copy)]
pub(crate) struct Placed<'ast, 'arena, T> {
    pub(crate) item: T,
    pub(crate) within: Option<usize>,
    pub(crate) conditional: bool,
    pub(crate) guard: Option<&'ast Expression<'arena>>,
}

#[derive(Debug, Clone)]
pub(crate) enum Index<'ast, 'arena> {
    Position(i64),
    Key(&'ast Expression<'arena>),
}

#[derive(Debug, Clone)]
pub(crate) enum Write<'ast, 'arena> {
    Assign(&'ast Expression<'arena>),
    Merge(&'ast Expression<'arena>),
    Concat(&'ast Expression<'arena>),
    Element(
        Vec<Option<&'ast Expression<'arena>>>,
        Option<&'ast Expression<'arena>>,
    ),
    Destructure(&'ast Expression<'arena>, Vec<Index<'ast, 'arena>>),
    LoopKey(usize),
    LoopValue(usize, Vec<Index<'ast, 'arena>>),
    Unknown,
}

#[derive(Debug, Clone)]
pub(crate) struct Loop<'ast, 'arena> {
    pub(crate) iterated: &'ast Expression<'arena>,
    pub(crate) parent: Option<usize>,
    pub(crate) key: Option<String>,
    pub(crate) values: Vec<(String, Vec<Index<'ast, 'arena>>)>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Variables {
    Named,
    Dynamic,
}

#[derive(Debug)]
pub(crate) struct Unit<'ast, 'arena> {
    pub(crate) owner: Option<String>,
    pub(crate) method: Option<String>,
    pub(crate) member: Option<Member>,
    pub(crate) parameters: Vec<&'ast FunctionLikeParameter<'arena>>,
    pub(crate) loops: Vec<Loop<'ast, 'arena>>,
    pub(crate) writes: Vec<(String, Placed<'ast, 'arena, Write<'ast, 'arena>>)>,
    pub(crate) registrations: Vec<Placed<'ast, 'arena, Registration<'ast, 'arena>>>,
    pub(crate) returns: Vec<Placed<'ast, 'arena, &'ast Expression<'arena>>>,
    pub(crate) passes: Vec<Placed<'ast, 'arena, &'ast Expression<'arena>>>,
    pub(crate) variables: Variables,
    open: Vec<usize>,
    branches: usize,
    guards: Vec<(&'ast Expression<'arena>, Span)>,
}

impl<'ast, 'arena> Unit<'ast, 'arena> {
    const fn new(
        owner: Option<String>,
        method: Option<String>,
        member: Option<Member>,
        parameters: Vec<&'ast FunctionLikeParameter<'arena>>,
    ) -> Self {
        return Self {
            owner,
            method,
            member,
            parameters,
            loops: Vec::new(),
            writes: Vec::new(),
            registrations: Vec::new(),
            returns: Vec::new(),
            passes: Vec::new(),
            variables: Variables::Named,
            open: Vec::new(),
            branches: 0,
            guards: Vec::new(),
        };
    }

    fn within(&self) -> Option<usize> {
        return self.open.last().copied();
    }

    fn placed<T>(&self, item: T) -> Placed<'ast, 'arena, T> {
        return Placed {
            item,
            within: self.within(),
            conditional: self.branches > 0,
            guard: None,
        };
    }

    fn write(&mut self, variable: String, write: Write<'ast, 'arena>) {
        let written = match &write {
            Write::Assign(value)
            | Write::Merge(value)
            | Write::Concat(value)
            | Write::Destructure(value, _)
            | Write::Element(_, Some(value)) => Some(value.span()),
            Write::Element(_, None) | Write::LoopKey(_) | Write::LoopValue(..) | Write::Unknown => {
                None
            }
        };
        let guard = written.and_then(|written| {
            return self
                .guards
                .iter()
                .rev()
                .find(|(_, then)| {
                    return then.start.offset <= written.start.offset
                        && written.end.offset <= then.end.offset;
                })
                .map(|(condition, _)| return *condition);
        });
        let placed = Placed {
            guard,
            ..self.placed(write)
        };
        self.writes.push((variable, placed));
    }

    pub(crate) fn writes_outside_loops(&self, variable: &str) -> bool {
        return self.writes.iter().any(|(written, placed)| {
            return written == variable
                && !matches!(placed.item, Write::LoopKey(_) | Write::LoopValue(..));
        });
    }

    pub(crate) fn is_written(&self, variable: &str) -> bool {
        return self
            .writes
            .iter()
            .any(|(written, _)| return written == variable);
    }
}

pub(crate) struct Units<'ast, 'arena> {
    pub(crate) all: Vec<Unit<'ast, 'arena>>,
    open: Vec<usize>,
    classes: Vec<Option<String>>,
}

impl Default for Units<'_, '_> {
    fn default() -> Self {
        return Self {
            all: vec![Unit::new(None, None, None, Vec::new())],
            open: vec![0],
            classes: Vec::new(),
        };
    }
}

impl<'ast, 'arena> Units<'ast, 'arena> {
    fn current(&mut self) -> Option<&mut Unit<'ast, 'arena>> {
        let position = *self.open.last()?;
        return self.all.get_mut(position);
    }

    fn class(&self) -> Option<String> {
        return self.classes.last().cloned().flatten();
    }

    fn member(&self) -> Option<Member> {
        let position = *self.open.last()?;
        return self.all.get(position)?.member.clone();
    }

    fn open(&mut self, unit: Unit<'ast, 'arena>) {
        self.all.push(unit);
        self.open.push(self.all.len().saturating_sub(1));
    }

    fn close(&mut self) {
        self.open.pop();
    }

    pub(crate) fn method(&self, class: &str, name: &str) -> Option<&Unit<'ast, 'arena>> {
        return self.all.iter().find(|unit| {
            return unit
                .owner
                .as_deref()
                .is_some_and(|owner| return owner.eq_ignore_ascii_case(class))
                && unit
                    .method
                    .as_deref()
                    .is_some_and(|method| return method.eq_ignore_ascii_case(name));
        });
    }
}

fn enter(units: &mut Units<'_, '_>) {
    if let Some(unit) = units.current() {
        unit.branches = unit.branches.saturating_add(1);
    }
}

fn leave(units: &mut Units<'_, '_>) {
    if let Some(unit) = units.current() {
        unit.branches = unit.branches.saturating_sub(1);
    }
}

pub(crate) struct Collector<'n, 'arena> {
    pub(crate) names: &'n ResolvedNames<'arena>,
    pub(crate) by_reference: &'n ByReference,
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

pub(crate) fn variable_name(name: &[u8]) -> String {
    return text(name.strip_prefix(b"$").unwrap_or(name));
}

fn direct(expression: &Expression<'_>) -> Option<String> {
    return match expression.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => Some(variable_name(variable.name)),
        _ => None,
    };
}

const PROPERTY: &str = "->";

pub(crate) fn property_variable(property: &str) -> String {
    return format!("{PROPERTY}{property}");
}

pub(crate) fn variable_property(variable: &str) -> Option<&str> {
    return variable.strip_prefix(PROPERTY);
}

fn own_property(expression: &Expression<'_>) -> Option<String> {
    let Expression::Access(Access::Property(access)) = expression else {
        return None;
    };
    let ClassLikeMemberSelector::Identifier(property) = &access.property else {
        return None;
    };
    return is_this(access.object.unparenthesized())
        .then(|| return property_variable(&text(property.value)));
}

fn element_path<'ast, 'arena>(
    expression: &'ast Expression<'arena>,
    path: &mut Vec<Option<&'ast Expression<'arena>>>,
) -> Option<String> {
    return match expression.unparenthesized() {
        Expression::ArrayAccess(access) => {
            let root = element_path(access.array, path)?;
            path.push(Some(access.index));
            Some(root)
        }
        Expression::ArrayAppend(append) => {
            let root = element_path(append.array, path)?;
            path.push(None);
            Some(root)
        }
        other => direct(other).or_else(|| return own_property(other)),
    };
}

impl<'ast, 'arena> Collector<'_, 'arena> {
    fn destructure(
        targets: impl Iterator<Item = &'ast ArrayElement<'arena>>,
        prefix: &[Index<'ast, 'arena>],
        found: &mut Vec<(String, Vec<Index<'ast, 'arena>>)>,
        unknown: &mut Vec<String>,
    ) {
        let mut position = 0_i64;
        for element in targets {
            let (index, target) = match element {
                ArrayElement::KeyValue(pair) => (Index::Key(pair.key), pair.value),
                ArrayElement::Value(value) => {
                    let index = Index::Position(position);
                    position = position.saturating_add(1);
                    (index, value.value)
                }
                ArrayElement::Missing(_) => {
                    position = position.saturating_add(1);
                    continue;
                }
                ArrayElement::Variadic(_) => continue,
            };
            let mut path = prefix.to_vec();
            path.push(index);
            Self::target(target, path, found, unknown);
        }
    }

    fn target(
        target: &'ast Expression<'arena>,
        path: Vec<Index<'ast, 'arena>>,
        found: &mut Vec<(String, Vec<Index<'ast, 'arena>>)>,
        unknown: &mut Vec<String>,
    ) {
        match target.unparenthesized() {
            Expression::Variable(Variable::Direct(variable)) => {
                found.push((variable_name(variable.name), path));
            }
            Expression::Array(array) => {
                Self::destructure(array.elements.iter(), &path, found, unknown);
            }
            Expression::List(list) => {
                Self::destructure(list.elements.iter(), &path, found, unknown);
            }
            Expression::UnaryPrefix(unary) if unary.operator.is_reference() => {
                Self::target(unary.operand, path, found, unknown);
            }
            other => {
                let mut ignored = Vec::new();
                if let Some(root) = element_path(other, &mut ignored) {
                    unknown.push(root);
                }
            }
        }
    }

    fn mark(expression: &'ast Expression<'arena>, units: &mut Units<'ast, 'arena>) {
        let mut ignored = Vec::new();
        let root = match expression.unparenthesized() {
            Expression::Variable(Variable::Direct(_))
            | Expression::ArrayAccess(_)
            | Expression::ArrayAppend(_) => element_path(expression, &mut ignored),
            Expression::Variable(_) => {
                if let Some(unit) = units.current() {
                    unit.variables = Variables::Dynamic;
                }
                None
            }
            Expression::UnaryPrefix(unary) if unary.operator.is_reference() => {
                Self::mark(unary.operand, units);
                None
            }
            Expression::Array(_) | Expression::List(_) => {
                let mut found = Vec::new();
                let mut unknown = Vec::new();
                Self::target(expression, Vec::new(), &mut found, &mut unknown);
                if let Some(unit) = units.current() {
                    for variable in found
                        .into_iter()
                        .map(|(name, _)| return name)
                        .chain(unknown)
                    {
                        unit.write(variable, Write::Unknown);
                    }
                }
                None
            }
            _ => None,
        };
        if let (Some(root), Some(unit)) = (root, units.current()) {
            unit.write(root, Write::Unknown);
        }
    }

    fn arguments(
        arguments: &'ast ArgumentList<'arena>,
        parameters: Option<&Vec<crate::inferred::Parameter>>,
        unknown_callee: bool,
        units: &mut Units<'ast, 'arena>,
    ) {
        for (position, argument) in arguments.arguments.iter().enumerate() {
            if unknown_callee || ByReference::writes(parameters, &Slot::of(position, argument)) {
                Self::mark(argument_value(argument), units);
            }
        }
    }

    fn pushes(
        call: &'ast mago_syntax::cst::FunctionCall<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) -> bool {
        let Expression::Identifier(identifier) = call.function else {
            return false;
        };
        let local = text(identifier.value());
        if !PUSHES
            .iter()
            .any(|push| return push.eq_ignore_ascii_case(local.trim_start_matches('\\')))
        {
            return false;
        }
        let mut arguments = call.argument_list.arguments.iter().map(argument_value);
        let Some(array) = arguments.next() else {
            return true;
        };
        let mut path = Vec::new();
        let Some(root) = element_path(array, &mut path) else {
            return true;
        };
        path.push(None);
        let Some(unit) = units.current() else {
            return true;
        };
        for value in arguments {
            unit.write(root.clone(), Write::Element(path.clone(), Some(value)));
        }
        return true;
    }

    fn registration(
        units: &mut Units<'ast, 'arena>,
        selector: &ClassLikeMemberSelector<'arena>,
        receiver: Receiver<'ast, 'arena>,
        arguments: &'ast ArgumentList<'arena>,
        call: Span,
    ) {
        let ClassLikeMemberSelector::Identifier(identifier) = selector else {
            return;
        };
        let (Some(registering), Some(unit)) = (registered(identifier.value), units.current())
        else {
            return;
        };
        let placed = unit.placed(Registration {
            receiver,
            registering,
            arguments,
            call,
        });
        unit.registrations.push(placed);
    }

    fn parameters(
        list: &'ast mago_syntax::cst::FunctionLikeParameterList<'arena>,
    ) -> Vec<&'ast FunctionLikeParameter<'arena>> {
        return list.parameters.iter().collect();
    }

    fn enter_class(
        &self,
        name: &mago_syntax::cst::LocalIdentifier<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        units
            .classes
            .push(Some(text(self.names.resolve(name).unwrap_or(name.value))));
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Units<'ast, 'arena>> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, units: &mut Units<'ast, 'arena>) {
        self.enter_class(&class.name, units);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, units: &mut Units<'ast, 'arena>) {
        units.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, units: &mut Units<'ast, 'arena>) {
        self.enter_class(&used.name, units);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, units: &mut Units<'ast, 'arena>) {
        units.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, units: &mut Units<'ast, 'arena>) {
        self.enter_class(&enumeration.name, units);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, units: &mut Units<'ast, 'arena>) {
        units.classes.pop();
    }

    fn walk_in_interface(
        &self,
        interface: &'ast Interface<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        self.enter_class(&interface.name, units);
    }

    fn walk_out_interface(&self, _: &'ast Interface<'arena>, units: &mut Units<'ast, 'arena>) {
        units.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        units.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        units.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, units: &mut Units<'ast, 'arena>) {
        let owner = units.class();
        let name = text(method.name.value);
        let member = owner.clone().map(|class| {
            return Member {
                class,
                method: name.clone(),
            };
        });
        let parameters = match method.body {
            MethodBody::Concrete(_) => Self::parameters(&method.parameter_list),
            MethodBody::Abstract(_) => Vec::new(),
        };
        units.open(Unit::new(owner, Some(name), member, parameters));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, units: &mut Units<'ast, 'arena>) {
        units.close();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, units: &mut Units<'ast, 'arena>) {
        units.open(Unit::new(
            None,
            None,
            None,
            Self::parameters(&function.parameter_list),
        ));
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, units: &mut Units<'ast, 'arena>) {
        units.close();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, units: &mut Units<'ast, 'arena>) {
        let (owner, member) = (units.class(), units.member());
        units.open(Unit::new(
            owner,
            None,
            member,
            Self::parameters(&closure.parameter_list),
        ));
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, units: &mut Units<'ast, 'arena>) {
        units.close();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        let (owner, member) = (units.class(), units.member());
        let mut unit = Unit::new(owner, None, member, Self::parameters(&arrow.parameter_list));
        unit.returns.push(Placed {
            item: arrow.expression,
            within: None,
            conditional: false,
            guard: None,
        });
        units.open(unit);
    }

    fn walk_out_arrow_function(
        &self,
        _: &'ast ArrowFunction<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        units.close();
    }

    fn walk_in_closure_use_clause_variable(
        &self,
        variable: &'ast ClosureUseClauseVariable<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if variable.ampersand.is_none() {
            return;
        }
        let Some(&enclosing) = units.open.iter().rev().nth(1) else {
            return;
        };
        if let Some(unit) = units.all.get_mut(enclosing) {
            unit.write(variable_name(variable.variable.name), Write::Unknown);
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, units: &mut Units<'ast, 'arena>) {
        let Some(unit) = units.current() else {
            return;
        };
        let (key, value) = match &foreach.target {
            ForeachTarget::Value(target) => (None, target.value),
            ForeachTarget::KeyValue(target) => (Some(target.key), target.value),
        };
        let mut values = Vec::new();
        let mut unknown = Vec::new();
        Self::target(value, Vec::new(), &mut values, &mut unknown);
        let key_name = key.and_then(direct);
        let index = unit.loops.len();
        unit.loops.push(Loop {
            iterated: foreach.expression,
            parent: unit.within(),
            key: key_name.clone(),
            values: values.clone(),
        });
        if let Some(name) = key_name {
            unit.write(name, Write::LoopKey(index));
        }
        for (name, path) in values {
            unit.write(name, Write::LoopValue(index, path));
        }
        for name in unknown {
            unit.write(name, Write::Unknown);
        }
        unit.open.push(index);
        enter(units);
    }

    fn walk_in_if(&self, statement: &'ast If<'arena>, units: &mut Units<'ast, 'arena>) {
        enter(units);
        let then = match &statement.body {
            IfBody::Statement(body) => Some(body.statement.span()),
            IfBody::ColonDelimited(body) => body
                .statements
                .first()
                .zip(body.statements.last())
                .map(|(first, last)| return first.span().join(last.span())),
        };
        if let (Some(unit), Some(then)) = (units.current(), then) {
            unit.guards.push((statement.condition, then));
        }
    }

    fn walk_out_if(&self, statement: &'ast If<'arena>, units: &mut Units<'ast, 'arena>) {
        leave(units);
        let opened = matches!(&statement.body, IfBody::Statement(_))
            || matches!(&statement.body, IfBody::ColonDelimited(body) if !body.statements.is_empty());
        if let (Some(unit), true) = (units.current(), opened) {
            unit.guards.pop();
        }
    }

    fn walk_out_foreach(&self, _: &'ast Foreach<'arena>, units: &mut Units<'ast, 'arena>) {
        leave(units);
        if let Some(unit) = units.current() {
            unit.open.pop();
        }
    }

    branches! {
        Units<'ast, 'arena>, enter, leave;
        walk_in_switch, walk_out_switch, Switch;
        walk_in_for, walk_out_for, For;
        walk_in_while, walk_out_while, While;
        walk_in_do_while, walk_out_do_while, DoWhile;
        walk_in_try, walk_out_try, Try;
        walk_in_conditional, walk_out_conditional, Conditional;
        walk_in_match, walk_out_match, Match;
    }

    fn walk_in_binary(&self, binary: &'ast Binary<'arena>, units: &mut Units<'ast, 'arena>) {
        if opens_branch(&binary.operator) {
            enter(units);
        }
    }

    fn walk_out_binary(&self, binary: &'ast Binary<'arena>, units: &mut Units<'ast, 'arena>) {
        if opens_branch(&binary.operator) {
            leave(units);
        }
    }

    fn walk_in_statement_expression(
        &self,
        statement: &'ast ExpressionStatement<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if !matches!(
            statement.expression.unparenthesized(),
            Expression::Call(Call::Method(_) | Call::NullSafeMethod(_) | Call::StaticMethod(_))
        ) {
            return;
        }
        if let Some(unit) = units.current() {
            let placed = unit.placed(statement.expression);
            unit.passes.push(placed);
        }
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        let lhs = assignment.lhs.unparenthesized();
        if let Expression::Array(_) | Expression::List(_) = lhs {
            if !matches!(assignment.operator, AssignmentOperator::Assign(_)) {
                return;
            }
            let mut found = Vec::new();
            let mut unknown = Vec::new();
            Self::target(lhs, Vec::new(), &mut found, &mut unknown);
            let Some(unit) = units.current() else {
                return;
            };
            for (name, path) in found {
                unit.write(name, Write::Destructure(assignment.rhs, path));
            }
            for name in unknown {
                unit.write(name, Write::Unknown);
            }
            return;
        }
        if let Expression::Variable(Variable::Indirect(_) | Variable::Nested(_)) = lhs {
            if let Some(unit) = units.current() {
                unit.variables = Variables::Dynamic;
            }
            return;
        }
        let mut path = Vec::new();
        let Some(root) = element_path(lhs, &mut path) else {
            return;
        };
        let Some(unit) = units.current() else {
            return;
        };
        let replaces = matches!(
            assignment.operator,
            AssignmentOperator::Assign(_) | AssignmentOperator::Coalesce(_)
        );
        let write = match (path.is_empty(), &assignment.operator) {
            (true, _) if replaces => Write::Assign(assignment.rhs),
            (true, AssignmentOperator::Addition(_)) => Write::Merge(assignment.rhs),
            (true, AssignmentOperator::Concat(_)) => Write::Concat(assignment.rhs),
            (true, _) => Write::Unknown,
            (false, _) if replaces => Write::Element(path, Some(assignment.rhs)),
            (false, _) => Write::Element(path, None),
        };
        unit.write(root, write);
    }

    fn walk_in_unary_prefix(
        &self,
        unary: &'ast UnaryPrefix<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::Reference(_)
                | UnaryPrefixOperator::PreIncrement(_)
                | UnaryPrefixOperator::PreDecrement(_)
        ) {
            Self::mark(unary.operand, units);
        }
    }

    fn walk_in_unary_postfix(
        &self,
        unary: &'ast UnaryPostfix<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        Self::mark(unary.operand, units);
    }

    fn walk_in_global(&self, global: &'ast Global<'arena>, units: &mut Units<'ast, 'arena>) {
        let Some(unit) = units.current() else {
            return;
        };
        for variable in &global.variables {
            match variable {
                Variable::Direct(direct) => unit.write(variable_name(direct.name), Write::Unknown),
                Variable::Indirect(_) | Variable::Nested(_) => unit.variables = Variables::Dynamic,
            }
        }
    }

    fn walk_in_static(&self, statics: &'ast Static<'arena>, units: &mut Units<'ast, 'arena>) {
        let Some(unit) = units.current() else {
            return;
        };
        for item in &statics.items {
            let variable = match item {
                StaticItem::Abstract(item) => &item.variable,
                StaticItem::Concrete(item) => &item.variable,
            };
            unit.write(variable_name(variable.name), Write::Unknown);
        }
    }

    fn walk_in_try_catch_clause(
        &self,
        clause: &'ast TryCatchClause<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if let (Some(variable), Some(unit)) = (&clause.variable, units.current()) {
            unit.write(variable_name(variable.name), Write::Unknown);
        }
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, units: &mut Units<'ast, 'arena>) {
        let (Some(value), Some(unit)) = (statement.value, units.current()) else {
            return;
        };
        let placed = unit.placed(value);
        unit.returns.push(placed);
    }

    fn walk_in_call(&self, call: &'ast Call<'arena>, units: &mut Units<'ast, 'arena>) {
        match call {
            Call::Function(function) => {
                if Self::pushes(function, units) {
                    return;
                }
                let (parameters, unknown) = match function.function {
                    Expression::Identifier(identifier) => (
                        self.by_reference
                            .function(&text(self.names.get(identifier)), &text(identifier.value())),
                        false,
                    ),
                    _ => (None, true),
                };
                Self::arguments(&function.argument_list, parameters, unknown, units);
            }
            Call::Method(MethodCall {
                object,
                method,
                argument_list,
                ..
            })
            | Call::NullSafeMethod(NullSafeMethodCall {
                object,
                method,
                argument_list,
                ..
            }) => {
                Self::registration(
                    units,
                    method,
                    Receiver::Object(object),
                    argument_list,
                    call.span(),
                );
                let (parameters, unknown) = self.by_reference.selected(method);
                Self::arguments(argument_list, parameters, unknown, units);
            }
            Call::StaticMethod(StaticMethodCall {
                class,
                method,
                argument_list,
                ..
            }) => {
                Self::registration(
                    units,
                    method,
                    Receiver::Class(class),
                    argument_list,
                    call.span(),
                );
                let (parameters, unknown) = self.by_reference.selected(method);
                Self::arguments(argument_list, parameters, unknown, units);
            }
        }
    }
}
