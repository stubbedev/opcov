use std::collections::BTreeSet;

use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, ArgumentList, ArrayElement, ArrowFunction, Assignment,
    AssignmentOperator, Binary, Break, Call, Class, ClassLikeMemberSelector, Closure,
    ClosureUseClauseVariable, Conditional, Continue, DieConstruct, DoWhile, Enum, ExitConstruct,
    Expression, ExpressionStatement, For, Foreach, ForeachTarget, Function, FunctionLikeParameter,
    Global, If, IfBody, Interface, Literal, Match, Method, MethodBody, MethodCall,
    NullSafeMethodCall, Return, Sequence, Statement, Static, StaticItem, StaticMethodCall, Switch,
    SwitchBody, SwitchCase, Throw, Trait, Try, TryCatchClause, UnaryPostfix, UnaryPrefix,
    UnaryPrefixOperator, Variable, While,
};
use mago_syntax::walker::Walker;

use super::container::{branches, opens_branch};
use super::values::{Callable, Member};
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
pub(crate) struct Placed<T> {
    pub(crate) item: T,
    pub(crate) point: usize,
    pub(crate) conditional: bool,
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
    Unknown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Certainty {
    Always,
    Maybe,
}

#[derive(Debug, Clone)]
pub(crate) struct Loop<'ast, 'arena> {
    pub(crate) iterated: &'ast Expression<'arena>,
    pub(crate) key: Option<String>,
    pub(crate) values: Vec<(String, Vec<Index<'ast, 'arena>>)>,
}

#[derive(Debug, Clone)]
pub(crate) struct Arm<'ast, 'arena> {
    pub(crate) guard: Option<&'ast Expression<'arena>>,
    pub(crate) body: Vec<Node<'ast, 'arena>>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Jump {
    Return,
    Break(usize),
    Continue(usize),
    Exit,
}

#[derive(Debug, Clone)]
pub(crate) enum Node<'ast, 'arena> {
    Write {
        variable: String,
        write: Write<'ast, 'arena>,
        certainty: Certainty,
    },
    Destructure {
        source: &'ast Expression<'arena>,
        targets: Vec<(String, Vec<Index<'ast, 'arena>>)>,
        certainty: Certainty,
    },
    Point(usize),
    Jump(Jump),
    OwnCall(&'ast Call<'arena>),
    Branch {
        arms: Vec<Arm<'ast, 'arena>>,
        exhaustive: bool,
    },
    Switch {
        cases: Vec<Vec<Self>>,
        exhaustive: bool,
    },
    Loop {
        looped: Option<usize>,
        body: Vec<Self>,
    },
}

#[derive(Debug, Clone, Copy)]
enum Shape {
    Branch { exhaustive: bool },
    Switch { exhaustive: bool },
    Loop(Option<usize>),
}

#[derive(Debug)]
struct Construct<'ast, 'arena> {
    start: u32,
    shape: Shape,
    arms: Vec<((u32, u32), Arm<'ast, 'arena>)>,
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
    pub(crate) within: Option<Callable>,
    pub(crate) parameters: Vec<&'ast FunctionLikeParameter<'arena>>,
    pub(crate) loops: Vec<Loop<'ast, 'arena>>,
    pub(crate) flow: Vec<Node<'ast, 'arena>>,
    pub(crate) points: usize,
    pub(crate) written: BTreeSet<String>,
    pub(crate) registrations: Vec<Placed<Registration<'ast, 'arena>>>,
    pub(crate) returns: Vec<Placed<&'ast Expression<'arena>>>,
    pub(crate) passes: Vec<Placed<&'ast Expression<'arena>>>,
    pub(crate) variables: Variables,
    constructs: Vec<Construct<'ast, 'arena>>,
    branches: usize,
    optional: usize,
}

impl<'ast, 'arena> Unit<'ast, 'arena> {
    const fn new(
        owner: Option<String>,
        method: Option<String>,
        within: Option<Callable>,
        parameters: Vec<&'ast FunctionLikeParameter<'arena>>,
    ) -> Self {
        return Self {
            owner,
            method,
            within,
            parameters,
            loops: Vec::new(),
            flow: Vec::new(),
            points: 0,
            written: BTreeSet::new(),
            registrations: Vec::new(),
            returns: Vec::new(),
            passes: Vec::new(),
            variables: Variables::Named,
            constructs: Vec::new(),
            branches: 0,
            optional: 0,
        };
    }

    fn push(&mut self, at: u32, node: Node<'ast, 'arena>) {
        for construct in self.constructs.iter_mut().rev() {
            if let Some((_, arm)) = construct
                .arms
                .iter_mut()
                .find(|((start, end), _)| return *start <= at && at < *end)
            {
                arm.body.push(node);
                return;
            }
        }
        self.flow.push(node);
    }

    fn placed<T>(&mut self, item: T, at: u32) -> Placed<T> {
        let point = self.points;
        self.points = self.points.saturating_add(1);
        self.push(at, Node::Point(point));
        return Placed {
            item,
            point,
            conditional: self.branches > 0,
        };
    }

    const fn certainty(&self) -> Certainty {
        return if self.optional > 0 {
            Certainty::Maybe
        } else {
            Certainty::Always
        };
    }

    fn write(&mut self, variable: String, write: Write<'ast, 'arena>, at: u32) {
        let certainty = self.certainty();
        self.record(variable, write, certainty, at);
    }

    fn jump(&mut self, jump: Jump, at: u32) {
        if self.optional == 0 {
            self.push(at, Node::Jump(jump));
        }
    }

    fn record(
        &mut self,
        variable: String,
        write: Write<'ast, 'arena>,
        certainty: Certainty,
        at: u32,
    ) {
        self.written.insert(variable.clone());
        self.push(
            at,
            Node::Write {
                variable,
                write,
                certainty,
            },
        );
    }

    fn construct(
        &mut self,
        start: u32,
        shape: Shape,
        arms: Vec<((u32, u32), Option<&'ast Expression<'arena>>)>,
    ) {
        self.branches = self.branches.saturating_add(1);
        self.constructs.push(Construct {
            start,
            shape,
            arms: arms
                .into_iter()
                .map(|(range, guard)| {
                    return (
                        range,
                        Arm {
                            guard,
                            body: Vec::new(),
                        },
                    );
                })
                .collect(),
        });
    }

    fn finish(&mut self) {
        self.branches = self.branches.saturating_sub(1);
        let Some(construct) = self.constructs.pop() else {
            return;
        };
        let mut arms = construct.arms.into_iter().map(|(_, arm)| return arm);
        let node = match construct.shape {
            Shape::Branch { exhaustive } => Node::Branch {
                arms: arms.collect(),
                exhaustive,
            },
            Shape::Switch { exhaustive } => Node::Switch {
                cases: arms.map(|arm| return arm.body).collect(),
                exhaustive,
            },
            Shape::Loop(looped) => Node::Loop {
                looped,
                body: arms.next().map_or_else(Vec::new, |arm| return arm.body),
            },
        };
        self.push(construct.start, node);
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

    fn within(&self) -> Option<Callable> {
        let position = *self.open.last()?;
        return self.all.get(position)?.within.clone();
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
        unit.optional = unit.optional.saturating_add(1);
    }
}

fn leave(units: &mut Units<'_, '_>) {
    if let Some(unit) = units.current() {
        unit.branches = unit.branches.saturating_sub(1);
        unit.optional = unit.optional.saturating_sub(1);
    }
}

fn level(expression: Option<&Expression<'_>>) -> usize {
    return expression
        .and_then(|expression| {
            return match expression.unparenthesized() {
                Expression::Literal(Literal::Integer(integer)) => integer.value,
                _ => None,
            };
        })
        .and_then(|level| return usize::try_from(level).ok())
        .filter(|level| return *level > 0)
        .unwrap_or(1);
}

const fn range(span: Span) -> (u32, u32) {
    return (span.start.offset, span.end.offset);
}

fn statements_range(statements: &Sequence<'_, Statement<'_>>, fallback: Span) -> (u32, u32) {
    return statements.first().zip(statements.last()).map_or_else(
        || return range(fallback),
        |(first, last)| return range(first.span().join(last.span())),
    );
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
        let at = expression.span().start.offset;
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
                        unit.record(variable, Write::Unknown, Certainty::Maybe, at);
                    }
                }
                None
            }
            _ => None,
        };
        if let (Some(root), Some(unit)) = (root, units.current()) {
            unit.record(root, Write::Unknown, Certainty::Maybe, at);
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
        let at = call.span().start.offset;
        for value in arguments {
            unit.write(root.clone(), Write::Element(path.clone(), Some(value)), at);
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
        let placed = unit.placed(
            Registration {
                receiver,
                registering,
                arguments,
                call,
            },
            call.start.offset,
        );
        unit.registrations.push(placed);
    }

    fn looping(span: Span, units: &mut Units<'ast, 'arena>) {
        if let Some(unit) = units.current() {
            unit.construct(
                span.start.offset,
                Shape::Loop(None),
                vec![(range(span), None)],
            );
        }
    }

    fn finished(units: &mut Units<'ast, 'arena>) {
        if let Some(unit) = units.current() {
            unit.finish();
        }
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
        let within = owner.clone().map(|class| {
            return Callable::Method(Member {
                class,
                method: name.clone(),
            });
        });
        let parameters = match method.body {
            MethodBody::Concrete(_) => Self::parameters(&method.parameter_list),
            MethodBody::Abstract(_) => Vec::new(),
        };
        units.open(Unit::new(owner, Some(name), within, parameters));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, units: &mut Units<'ast, 'arena>) {
        units.close();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, units: &mut Units<'ast, 'arena>) {
        let name = text(
            self.names
                .resolve(&function.name)
                .unwrap_or(function.name.value),
        );
        units.open(Unit::new(
            None,
            None,
            Some(Callable::Function(name)),
            Self::parameters(&function.parameter_list),
        ));
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, units: &mut Units<'ast, 'arena>) {
        units.close();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, units: &mut Units<'ast, 'arena>) {
        let (owner, within) = (units.class(), units.within());
        units.open(Unit::new(
            owner,
            None,
            within,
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
        let (owner, within) = (units.class(), units.within());
        units.open(Unit::new(
            owner,
            None,
            within,
            Self::parameters(&arrow.parameter_list),
        ));
    }

    fn walk_out_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if let Some(unit) = units.current() {
            let at = arrow.expression.span().start.offset;
            let placed = unit.placed(arrow.expression, at);
            unit.returns.push(placed);
            unit.push(at, Node::Jump(Jump::Return));
        }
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
            unit.record(
                variable_name(variable.variable.name),
                Write::Unknown,
                Certainty::Maybe,
                variable.span().start.offset,
            );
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
        unit.written.extend(key_name.iter().cloned());
        unit.written
            .extend(values.iter().map(|(name, _)| return name.clone()));
        unit.loops.push(Loop {
            iterated: foreach.expression,
            key: key_name,
            values,
        });
        let body = foreach.body.span();
        unit.construct(
            foreach.span().start.offset,
            Shape::Loop(Some(index)),
            vec![(range(body), None)],
        );
        for name in unknown {
            unit.write(name, Write::Unknown, body.start.offset);
        }
    }

    fn walk_out_foreach(&self, _: &'ast Foreach<'arena>, units: &mut Units<'ast, 'arena>) {
        if let Some(unit) = units.current() {
            unit.finish();
        }
    }

    fn walk_in_for(&self, statement: &'ast For<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::looping(statement.span(), units);
    }

    fn walk_out_for(&self, _: &'ast For<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::finished(units);
    }

    fn walk_in_while(&self, statement: &'ast While<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::looping(statement.span(), units);
    }

    fn walk_out_while(&self, _: &'ast While<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::finished(units);
    }

    fn walk_in_do_while(&self, statement: &'ast DoWhile<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::looping(statement.span(), units);
    }

    fn walk_out_do_while(&self, _: &'ast DoWhile<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::finished(units);
    }

    fn walk_in_if(&self, statement: &'ast If<'arena>, units: &mut Units<'ast, 'arena>) {
        let mut arms = Vec::new();
        let exhaustive = match &statement.body {
            IfBody::Statement(body) => {
                arms.push((range(body.statement.span()), Some(statement.condition)));
                for clause in &body.else_if_clauses {
                    arms.push((range(clause.span()), Some(clause.condition)));
                }
                if let Some(clause) = &body.else_clause {
                    arms.push((range(clause.span()), None));
                }
                body.else_clause.is_some()
            }
            IfBody::ColonDelimited(body) => {
                arms.push((
                    statements_range(&body.statements, body.colon),
                    Some(statement.condition),
                ));
                for clause in &body.else_if_clauses {
                    arms.push((range(clause.span()), Some(clause.condition)));
                }
                if let Some(clause) = &body.else_clause {
                    arms.push((range(clause.span()), None));
                }
                body.else_clause.is_some()
            }
        };
        if let Some(unit) = units.current() {
            unit.construct(
                statement.span().start.offset,
                Shape::Branch { exhaustive },
                arms,
            );
        }
    }

    fn walk_out_if(&self, _: &'ast If<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::finished(units);
    }

    fn walk_in_switch(&self, statement: &'ast Switch<'arena>, units: &mut Units<'ast, 'arena>) {
        let cases = match &statement.body {
            SwitchBody::BraceDelimited(body) => &body.cases,
            SwitchBody::ColonDelimited(body) => &body.cases,
        };
        let exhaustive = cases
            .iter()
            .any(|case| return matches!(case, SwitchCase::Default(_)));
        let arms = cases
            .iter()
            .map(|case| return (range(case.span()), None))
            .collect();
        if let Some(unit) = units.current() {
            unit.construct(
                statement.span().start.offset,
                Shape::Switch { exhaustive },
                arms,
            );
        }
    }

    fn walk_out_switch(&self, _: &'ast Switch<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::finished(units);
    }

    fn walk_in_try(&self, statement: &'ast Try<'arena>, units: &mut Units<'ast, 'arena>) {
        let mut arms = vec![(range(statement.block.span()), None)];
        arms.extend(
            statement
                .catch_clauses
                .iter()
                .map(|clause| return (range(clause.span()), None)),
        );
        arms.extend(
            statement
                .finally_clause
                .iter()
                .map(|clause| return (range(clause.span()), None)),
        );
        if let Some(unit) = units.current() {
            unit.construct(
                statement.span().start.offset,
                Shape::Branch { exhaustive: false },
                arms,
            );
        }
    }

    fn walk_out_try(&self, _: &'ast Try<'arena>, units: &mut Units<'ast, 'arena>) {
        Self::finished(units);
    }

    branches! {
        Units<'ast, 'arena>, enter, leave;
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

    fn walk_out_statement_expression(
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
            let placed = unit.placed(statement.expression, statement.span().start.offset);
            unit.passes.push(placed);
        }
    }

    fn walk_out_assignment(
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
            let at = assignment.span().start.offset;
            let certainty = unit.certainty();
            unit.written
                .extend(found.iter().map(|(name, _)| return name.clone()));
            unit.push(
                at,
                Node::Destructure {
                    source: assignment.rhs,
                    targets: found,
                    certainty,
                },
            );
            for name in unknown {
                unit.write(name, Write::Unknown, at);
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
        let certainty = if matches!(assignment.operator, AssignmentOperator::Coalesce(_)) {
            Certainty::Maybe
        } else {
            unit.certainty()
        };
        let write = match (path.is_empty(), &assignment.operator) {
            (true, _) if replaces => Write::Assign(assignment.rhs),
            (true, AssignmentOperator::Addition(_)) => Write::Merge(assignment.rhs),
            (true, AssignmentOperator::Concat(_)) => Write::Concat(assignment.rhs),
            (true, _) => Write::Unknown,
            (false, _) if replaces => Write::Element(path, Some(assignment.rhs)),
            (false, _) => Write::Element(path, None),
        };
        unit.record(root, write, certainty, assignment.span().start.offset);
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
                Variable::Direct(direct) => unit.write(
                    variable_name(direct.name),
                    Write::Unknown,
                    direct.span().start.offset,
                ),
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
            unit.write(
                variable_name(variable.name),
                Write::Unknown,
                variable.span().start.offset,
            );
        }
    }

    fn walk_in_try_catch_clause(
        &self,
        clause: &'ast TryCatchClause<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if let (Some(variable), Some(unit)) = (&clause.variable, units.current()) {
            unit.write(
                variable_name(variable.name),
                Write::Unknown,
                variable.span().start.offset,
            );
        }
    }

    fn walk_out_return(&self, statement: &'ast Return<'arena>, units: &mut Units<'ast, 'arena>) {
        let Some(unit) = units.current() else {
            return;
        };
        let at = statement.span().start.offset;
        if let Some(value) = statement.value {
            let placed = unit.placed(value, at);
            unit.returns.push(placed);
        }
        unit.jump(Jump::Return, at);
    }

    fn walk_in_break(&self, statement: &'ast Break<'arena>, units: &mut Units<'ast, 'arena>) {
        if let Some(unit) = units.current() {
            unit.jump(
                Jump::Break(level(statement.level)),
                statement.span().start.offset,
            );
        }
    }

    fn walk_in_continue(&self, statement: &'ast Continue<'arena>, units: &mut Units<'ast, 'arena>) {
        if let Some(unit) = units.current() {
            unit.jump(
                Jump::Continue(level(statement.level)),
                statement.span().start.offset,
            );
        }
    }

    fn walk_out_throw(&self, thrown: &'ast Throw<'arena>, units: &mut Units<'ast, 'arena>) {
        if let Some(unit) = units.current() {
            unit.jump(Jump::Exit, thrown.span().start.offset);
        }
    }

    fn walk_out_exit_construct(
        &self,
        construct: &'ast ExitConstruct<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if let Some(unit) = units.current() {
            unit.jump(Jump::Exit, construct.span().start.offset);
        }
    }

    fn walk_out_die_construct(
        &self,
        construct: &'ast DieConstruct<'arena>,
        units: &mut Units<'ast, 'arena>,
    ) {
        if let Some(unit) = units.current() {
            unit.jump(Jump::Exit, construct.span().start.offset);
        }
    }

    fn walk_out_call(&self, call: &'ast Call<'arena>, units: &mut Units<'ast, 'arena>) {
        let own = match call {
            Call::Function(_) => return,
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
                is_this(object.unparenthesized())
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
                matches!(
                    class.unparenthesized(),
                    Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_)
                )
            }
        };
        if let (true, Some(unit)) = (own, units.current()) {
            unit.push(call.span().start.offset, Node::OwnCall(call));
        }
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
                method,
                argument_list,
                ..
            })
            | Call::NullSafeMethod(NullSafeMethodCall {
                method,
                argument_list,
                ..
            })
            | Call::StaticMethod(StaticMethodCall {
                method,
                argument_list,
                ..
            }) => {
                let (parameters, unknown) = self.by_reference.selected(method);
                Self::arguments(argument_list, parameters, unknown, units);
            }
        }
    }
}
