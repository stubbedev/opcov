use std::collections::{BTreeMap, BTreeSet};

use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArrayElement, ArrowFunction, Assignment, Class,
    ClassLikeMember, ClassLikeMemberSelector, Closure, Enum, Expression, Foreach, ForeachTarget,
    Method, MethodBody, MethodCall, NullSafeMethodCall, NullSafePropertyAccess, Program,
    PropertyAccess, Return, Statement, StaticMethodCall, Trait, UnaryPostfix, UnaryPrefix,
    UnaryPrefixOperator, Unset, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::syntax::{THIS, argument_value, is_this};

pub(super) const CONSTRUCTOR: &str = "__construct";

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Own {
    This(String),
    Parent(String),
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) enum Body {
    Sets {
        property: String,
        parameter: usize,
    },
    Gets {
        property: String,
    },
    Delegates {
        method: String,
        arguments: Vec<usize>,
    },
    Keeps {
        written: BTreeSet<String>,
        calls: BTreeSet<Own>,
    },
    Opaque,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Holding {
    pub(crate) configured: BTreeSet<String>,
    pub(crate) calls: BTreeMap<String, BTreeSet<String>>,
    pub(crate) escapes: BTreeSet<String>,
    pub(crate) written: BTreeSet<String>,
    pub(crate) dynamic: bool,
    pub(crate) delegates: bool,
}

impl Holding {
    fn extend(&mut self, other: Self) {
        self.configured.extend(other.configured);
        for (property, calls) in other.calls {
            self.calls.entry(property).or_default().extend(calls);
        }
        self.escapes.extend(other.escapes);
        self.written.extend(other.written);
        self.dynamic |= other.dynamic;
        self.delegates |= other.delegates;
    }
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub(crate) struct Bodies {
    methods: BTreeMap<(String, String), Body>,
    holdings: BTreeMap<String, Holding>,
    #[serde(skip)]
    setters: BTreeSet<String>,
}

impl PartialEq for Bodies {
    fn eq(&self, other: &Self) -> bool {
        return self.methods == other.methods && self.holdings == other.holdings;
    }
}

impl Eq for Bodies {}

impl Bodies {
    fn insert(&mut self, key: (String, String), body: Body) {
        if matches!(body, Body::Sets { .. } | Body::Delegates { .. }) {
            self.setters.insert(key.1.clone());
        }
        self.methods.insert(key, body);
    }

    pub(crate) fn extend(&mut self, other: Self) {
        for (key, body) in other.methods {
            self.insert(key, body);
        }
        for (class, holding) in other.holdings {
            self.holdings.entry(class).or_default().extend(holding);
        }
    }

    pub(crate) fn holding(&self, class: &str) -> Option<&Holding> {
        return self.holdings.get(&class.to_ascii_lowercase());
    }

    pub(crate) fn configured(&self) -> impl Iterator<Item = (&str, &str)> {
        return self.holdings.iter().flat_map(|(class, holding)| {
            return holding
                .configured
                .iter()
                .map(move |property| return (class.as_str(), property.as_str()));
        });
    }

    pub(crate) fn assigned(&self) -> impl Iterator<Item = (&str, &str, usize)> {
        return self.methods.iter().filter_map(|((class, method), body)| {
            let Body::Sets {
                property,
                parameter,
            } = body
            else {
                return None;
            };
            if !method.eq_ignore_ascii_case(CONSTRUCTOR) {
                return None;
            }
            return Some((class.as_str(), property.as_str(), *parameter));
        });
    }

    pub(crate) fn of(&self, class: &str, method: &str) -> Option<&Body> {
        return self
            .methods
            .get(&(class.to_ascii_lowercase(), method.to_ascii_lowercase()));
    }

    pub(crate) fn sets(&self, method: &str) -> bool {
        return self.setters.contains(&method.to_ascii_lowercase());
    }
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn this_property(expression: &Expression<'_>) -> Option<String> {
    let Expression::Access(Access::Property(PropertyAccess {
        object,
        property: ClassLikeMemberSelector::Identifier(identifier),
        ..
    })) = expression.unparenthesized()
    else {
        return None;
    };
    return is_this(object).then(|| return text(identifier.value));
}

fn parameter_position(parameters: &[Parameter<'_>], expression: &Expression<'_>) -> Option<usize> {
    let Expression::Variable(Variable::Direct(variable)) = expression.unparenthesized() else {
        return None;
    };
    return parameters
        .iter()
        .position(|parameter| return parameter.name == variable.name && parameter.plain);
}

fn literal_member(selector: &ClassLikeMemberSelector<'_>) -> Option<String> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => {
            Some(text(identifier.value).to_ascii_lowercase())
        }
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

struct Parameter<'arena> {
    name: &'arena [u8],
    plain: bool,
}

fn delegated(parameters: &[Parameter<'_>], expression: &Expression<'_>) -> Option<Body> {
    let Expression::Call(mago_syntax::cst::Call::Method(call)) = expression.unparenthesized()
    else {
        return None;
    };
    if !is_this(call.object) {
        return None;
    }
    let method = literal_member(&call.method)?;
    let arguments: Option<Vec<usize>> = call
        .argument_list
        .arguments
        .iter()
        .map(|argument| {
            return match argument {
                Argument::Positional(positional) if positional.ellipsis.is_none() => {
                    parameter_position(parameters, positional.value)
                }
                Argument::Positional(_) | Argument::Named(_) => None,
            };
        })
        .collect();
    return Some(Body::Delegates {
        method,
        arguments: arguments?,
    });
}

fn returns_this_or_nothing(statement: &Statement<'_>) -> bool {
    return match statement {
        Statement::Return(Return { value: None, .. }) => true,
        Statement::Return(Return {
            value: Some(value), ..
        }) => is_this(value.unparenthesized()),
        _ => false,
    };
}

fn shaped(parameters: &[Parameter<'_>], statements: &[&Statement<'_>]) -> Option<Body> {
    let (first, rest) = statements.split_first()?;
    if !rest
        .iter()
        .all(|statement| return returns_this_or_nothing(statement))
        || rest.len() > 1
    {
        return None;
    }
    return match first {
        Statement::Expression(statement) => match statement.expression.unparenthesized() {
            Expression::Assignment(Assignment {
                lhs,
                operator: mago_syntax::cst::AssignmentOperator::Assign(_),
                rhs,
            }) => Some(Body::Sets {
                property: this_property(lhs)?,
                parameter: parameter_position(parameters, rhs)?,
            }),
            other => delegated(parameters, other),
        },
        Statement::Return(Return {
            value: Some(value), ..
        }) if rest.is_empty() => this_property(value)
            .map(|property| return Body::Gets { property })
            .or_else(|| return delegated(parameters, value)),
        _ => None,
    };
}

#[derive(Default)]
struct Effects {
    written: BTreeSet<String>,
    calls: BTreeSet<Own>,
    allowed: BTreeSet<(u32, u32)>,
    opaque: bool,
    closures: usize,
    anonymous: Vec<bool>,
    hidden: usize,
}

impl Effects {
    fn allow(&mut self, expression: &Expression<'_>) {
        let span = expression.span();
        self.allowed.insert((span.start.offset, span.end.offset));
    }

    const fn visible(&self) -> bool {
        return self.hidden == 0;
    }

    fn write(&mut self, expression: &Expression<'_>) {
        written_into(expression, &mut self.written);
    }

    fn call_on_this(&mut self, object: &Expression<'_>, selector: &ClassLikeMemberSelector<'_>) {
        if !is_this(object) {
            return;
        }
        self.allow(object);
        match literal_member(selector) {
            Some(method) => {
                self.calls.insert(Own::This(method));
            }
            None => self.opaque = true,
        }
    }

    fn fetch_on_this(&mut self, object: &Expression<'_>, selector: &ClassLikeMemberSelector<'_>) {
        if !is_this(object) {
            return;
        }
        self.allow(object);
        if literal_member(selector).is_none() {
            self.opaque = true;
        }
    }
}

struct EffectWalker;

impl<'ast, 'arena> Walker<'ast, 'arena, Effects> for EffectWalker {
    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, effects: &mut Effects) {
        effects.anonymous.push(true);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, effects: &mut Effects) {
        effects.anonymous.pop();
    }

    fn walk_in_class_like_member(&self, _: &'ast ClassLikeMember<'arena>, effects: &mut Effects) {
        if effects.anonymous.last() == Some(&true) {
            effects.hidden = effects.hidden.saturating_add(1);
            effects.anonymous.push(false);
        }
    }

    fn walk_out_class_like_member(&self, _: &'ast ClassLikeMember<'arena>, effects: &mut Effects) {
        if effects.anonymous.last() == Some(&false) && effects.hidden > 0 {
            effects.anonymous.pop();
            effects.hidden = effects.hidden.saturating_sub(1);
        }
    }

    fn walk_in_closure(&self, _: &'ast Closure<'arena>, effects: &mut Effects) {
        effects.closures = effects.closures.saturating_add(1);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, effects: &mut Effects) {
        effects.closures = effects.closures.saturating_sub(1);
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, effects: &mut Effects) {
        effects.closures = effects.closures.saturating_add(1);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, effects: &mut Effects) {
        effects.closures = effects.closures.saturating_sub(1);
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, effects: &mut Effects) {
        if effects.visible() {
            effects.call_on_this(call.object, &call.method);
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        effects: &mut Effects,
    ) {
        if effects.visible() {
            effects.call_on_this(call.object, &call.method);
        }
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        effects: &mut Effects,
    ) {
        if !effects.visible() {
            return;
        }
        let own = match call.class {
            Expression::Self_(_) | Expression::Static(_) => Own::This,
            Expression::Parent(_) => Own::Parent,
            _ => return,
        };
        match literal_member(&call.method) {
            Some(method) => {
                effects.calls.insert(own(method));
            }
            None => effects.opaque = true,
        }
    }

    fn walk_in_property_access(&self, access: &'ast PropertyAccess<'arena>, effects: &mut Effects) {
        if effects.visible() {
            effects.fetch_on_this(access.object, &access.property);
        }
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        effects: &mut Effects,
    ) {
        if effects.visible() {
            effects.fetch_on_this(access.object, &access.property);
        }
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, effects: &mut Effects) {
        if let Some(value) = statement.value
            && effects.visible()
            && effects.closures == 0
            && is_this(value.unparenthesized())
        {
            effects.allow(value.unparenthesized());
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, effects: &mut Effects) {
        if effects.visible() {
            effects.write(assignment.lhs);
        }
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, effects: &mut Effects) {
        if effects.visible()
            && matches!(
                unary.operator,
                UnaryPrefixOperator::Reference(_)
                    | UnaryPrefixOperator::PreIncrement(_)
                    | UnaryPrefixOperator::PreDecrement(_)
            )
        {
            effects.write(unary.operand);
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, effects: &mut Effects) {
        if effects.visible() {
            effects.write(unary.operand);
        }
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, effects: &mut Effects) {
        if effects.visible() {
            for value in &unset.values {
                effects.write(value);
            }
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, effects: &mut Effects) {
        if !effects.visible() {
            return;
        }
        match &foreach.target {
            ForeachTarget::Value(target) => effects.write(target.value),
            ForeachTarget::KeyValue(target) => {
                effects.write(target.key);
                effects.write(target.value);
            }
        }
    }

    fn walk_in_argument(&self, argument: &'ast Argument<'arena>, effects: &mut Effects) {
        if effects.visible() {
            effects.write(argument_value(argument));
        }
    }

    fn walk_in_direct_variable(
        &self,
        variable: &'ast mago_syntax::cst::DirectVariable<'arena>,
        effects: &mut Effects,
    ) {
        if !effects.visible() || variable.name != THIS {
            return;
        }
        let span = variable.span;
        if !effects
            .allowed
            .contains(&(span.start.offset, span.end.offset))
        {
            effects.opaque = true;
        }
    }
}

fn written_into(expression: &Expression<'_>, written: &mut BTreeSet<String>) {
    match expression.unparenthesized() {
        Expression::ArrayAccess(access) => written_into(access.array, written),
        Expression::ArrayAppend(append) => written_into(append.array, written),
        Expression::Array(array) => written_elements(array.elements.iter(), written),
        Expression::LegacyArray(array) => written_elements(array.elements.iter(), written),
        Expression::List(list) => written_elements(list.elements.iter(), written),
        other => {
            if let Some(property) = this_property(other) {
                written.insert(property);
            }
        }
    }
}

fn written_elements<'a, 'arena: 'a>(
    elements: impl Iterator<Item = &'a ArrayElement<'arena>>,
    written: &mut BTreeSet<String>,
) {
    for element in elements {
        match element {
            ArrayElement::KeyValue(pair) => written_into(pair.value, written),
            ArrayElement::Value(value) => written_into(value.value, written),
            ArrayElement::Variadic(variadic) => written_into(variadic.value, written),
            ArrayElement::Missing(_) => {}
        }
    }
}

fn effects(body: &mago_syntax::cst::Block<'_>) -> Body {
    let mut effects = Effects::default();
    for statement in &body.statements {
        EffectWalker.walk_statement(statement, &mut effects);
    }
    if effects.opaque {
        return Body::Opaque;
    }
    return Body::Keeps {
        written: effects.written,
        calls: effects.calls,
    };
}

fn summarize(method: &Method<'_>) -> Option<Body> {
    let MethodBody::Concrete(block) = &method.body else {
        return None;
    };
    let parameters: Vec<Parameter<'_>> = method
        .parameter_list
        .parameters
        .iter()
        .map(|parameter| {
            return Parameter {
                name: parameter.variable.name,
                plain: parameter.ampersand.is_none() && parameter.ellipsis.is_none(),
            };
        })
        .collect();
    let statements: Vec<&Statement<'_>> = block
        .statements
        .iter()
        .filter(|statement| return !matches!(statement, Statement::Noop(_)))
        .collect();
    return Some(shaped(&parameters, &statements).unwrap_or_else(|| return effects(block)));
}

#[derive(Default)]
struct Collecting {
    classes: Vec<Option<String>>,
    bodies: Bodies,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl Collector<'_, '_> {
    fn enter(&self, name: &mago_syntax::cst::LocalIdentifier<'_>, collecting: &mut Collecting) {
        collecting.classes.push(Some(
            text(self.names.resolve(name).unwrap_or(name.value)).to_ascii_lowercase(),
        ));
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        self.enter(&class.name, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collecting: &mut Collecting) {
        self.enter(&used.name, collecting);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, collecting: &mut Collecting) {
        self.enter(&enumeration.name, collecting);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        let Some(Some(class)) = collecting.classes.last() else {
            return;
        };
        let Some(body) = summarize(method) else {
            return;
        };
        let class = class.clone();
        let key = (class.clone(), text(method.name.value).to_ascii_lowercase());
        collecting.bodies.insert(key, body);
        if let MethodBody::Concrete(block) = &method.body {
            let constructor = method
                .name
                .value
                .eq_ignore_ascii_case(CONSTRUCTOR.as_bytes());
            let delegates = constructor
                && block.statements.iter().any(|statement| {
                    let Statement::Expression(statement) = statement else {
                        return false;
                    };
                    let Expression::Call(mago_syntax::cst::Call::StaticMethod(call)) =
                        statement.expression.unparenthesized()
                    else {
                        return false;
                    };
                    return matches!(call.class, Expression::Parent(_))
                        && literal_member(&call.method).as_deref() == Some("__construct");
                });
            let mut held = Held {
                constructor,
                holding: Holding {
                    delegates,
                    ..Holding::default()
                },
                receivers: BTreeSet::new(),
            };
            for statement in &block.statements {
                HeldWalker.walk_statement(statement, &mut held);
            }
            collecting
                .bodies
                .holdings
                .entry(class)
                .or_default()
                .extend(held.holding);
        }
    }
}

struct Held {
    constructor: bool,
    holding: Holding,
    receivers: BTreeSet<(u32, u32)>,
}

struct HeldWalker;

impl HeldWalker {
    fn written(expression: &Expression<'_>, held: &mut Held) {
        if !held.constructor {
            written_into(expression, &mut held.holding.written);
        }
    }

    fn receiver(object: &Expression<'_>, selector: &ClassLikeMemberSelector<'_>, held: &mut Held) {
        let Some(property) = this_property(object) else {
            return;
        };
        let span = object.unparenthesized().span();
        held.receivers.insert((span.start.offset, span.end.offset));
        if held.constructor {
            held.holding.configured.insert(property);
            return;
        }
        match literal_member(selector) {
            Some(method) => {
                held.holding
                    .calls
                    .entry(property)
                    .or_default()
                    .insert(method);
            }
            None => {
                held.holding.escapes.insert(property);
            }
        }
    }

    fn fetched(
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        span: (u32, u32),
        held: &mut Held,
    ) {
        if !is_this(object.unparenthesized()) {
            return;
        }
        let Some(property) = literal_member_text(selector) else {
            held.holding.dynamic = true;
            return;
        };
        if !held.constructor && !held.receivers.contains(&span) {
            held.holding.escapes.insert(property);
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Held> for HeldWalker {
    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, held: &mut Held) {
        Self::written(assignment.lhs, held);
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, held: &mut Held) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::Reference(_)
                | UnaryPrefixOperator::PreIncrement(_)
                | UnaryPrefixOperator::PreDecrement(_)
        ) {
            Self::written(unary.operand, held);
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, held: &mut Held) {
        Self::written(unary.operand, held);
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, held: &mut Held) {
        for value in &unset.values {
            Self::written(value, held);
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, held: &mut Held) {
        match &foreach.target {
            ForeachTarget::Value(target) => Self::written(target.value, held),
            ForeachTarget::KeyValue(target) => {
                Self::written(target.key, held);
                Self::written(target.value, held);
            }
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, held: &mut Held) {
        Self::receiver(call.object, &call.method, held);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        held: &mut Held,
    ) {
        Self::receiver(call.object, &call.method, held);
    }

    fn walk_in_property_access(&self, access: &'ast PropertyAccess<'arena>, held: &mut Held) {
        let span = access.span();
        Self::fetched(
            access.object,
            &access.property,
            (span.start.offset, span.end.offset),
            held,
        );
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        held: &mut Held,
    ) {
        let span = access.span();
        Self::fetched(
            access.object,
            &access.property,
            (span.start.offset, span.end.offset),
            held,
        );
    }
}

fn literal_member_text(selector: &ClassLikeMemberSelector<'_>) -> Option<String> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(text(identifier.value)),
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

pub(super) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Bodies {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.bodies;
}
