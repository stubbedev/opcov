use std::collections::{BTreeMap, BTreeSet};

use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, ArrowFunction, Assignment, Class,
    ClassLikeMember, ClassLikeMemberSelector, Closure, Enum, Expression, Foreach, ForeachTarget,
    Function, FunctionCall, FunctionLikeParameterList, Interface, Literal, LiteralString, Method,
    MethodBody, MethodCall, NullSafeMethodCall, NullSafePropertyAccess, PartialApplication,
    Program, PropertyAccess, PropertyHook, Return, Statement, StaticMethodCall, Trait,
    UnaryPostfix, UnaryPrefix, UnaryPrefixOperator, Unset, Variable,
};
use mago_syntax::walker::{Walker, walk_class_like_member_selector};
use serde::{Deserialize, Serialize};

use super::scope::{Inherited, Scope, Scoped, scope};
use crate::syntax::{
    CALLBACK, Slot, THIS, UNSERIALIZERS, argument_value, class_or_string, function_name, is_this,
    short_name,
};

pub(super) const CONSTRUCTOR: &str = "__construct";
const CLONE: &[u8] = b"clone";
const REFLECTIVE_WRITES: [&str; 8] = [
    "newinstancewithoutconstructor",
    "newlazyghost",
    "newlazyproxy",
    "resetaslazyghost",
    "resetaslazyproxy",
    "setrawvalue",
    "setrawvaluewithoutlazyinitialization",
    "setvalue",
];
const HYDRATORS: [&str; 4] = ["denormalize", "deserialize", "hydrate", "instantiate"];
const FROM_CALLABLE: &str = "fromcallable";
const OPTIONS: &str = "options";
const ALLOWED_CLASSES: &[u8] = b"allowed_classes";
const UNSERIALIZED_DATA: &str = "data";
const STATIC_CALLBACK: &[u8] = b"::";
const CLONED_OBJECT: &str = "object";
const UOPZ: &[u8] = b"uopz_";
const TRAILING_CALLABLES: [(&str, usize); 10] = [
    ("array_diff_uassoc", 1),
    ("array_diff_ukey", 1),
    ("array_intersect_uassoc", 1),
    ("array_intersect_ukey", 1),
    ("array_udiff", 1),
    ("array_udiff_assoc", 1),
    ("array_udiff_uassoc", 2),
    ("array_uintersect", 1),
    ("array_uintersect_assoc", 1),
    ("array_uintersect_uassoc", 2),
];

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

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) enum Rewritten {
    Named(BTreeSet<String>),
    Any,
}

impl Default for Rewritten {
    fn default() -> Self {
        return Self::Named(BTreeSet::new());
    }
}

impl Rewritten {
    fn name(&mut self, property: String) {
        if let Self::Named(names) = self {
            names.insert(property);
        }
    }

    fn extend(&mut self, other: Self) {
        match other {
            Self::Any => *self = Self::Any,
            Self::Named(names) => {
                for name in names {
                    self.name(name);
                }
            }
        }
    }

    fn holding(&mut self, holding: Holding) {
        if holding.dynamic {
            *self = Self::Any;
            return;
        }
        self.extend(Self::Named(holding.written));
    }

    pub(crate) fn covers(&self, property: &str) -> bool {
        return match self {
            Self::Named(names) => names.contains(property),
            Self::Any => true,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Reached {
    pub(crate) class: String,
    pub(crate) method: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Passed {
    Slot(Slot),
    Spread,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Callee {
    Function(String),
    Method {
        class: Option<String>,
        method: String,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Handed {
    pub(crate) callee: Callee,
    pub(crate) passed: Passed,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub(crate) struct Bodies {
    methods: BTreeMap<(String, String), Body>,
    holdings: BTreeMap<String, Holding>,
    rewritten: Rewritten,
    declared: BTreeSet<String>,
    functions: BTreeSet<String>,
    hydrated: BTreeSet<String>,
    reached: BTreeSet<Reached>,
    handed: BTreeSet<Handed>,
    #[serde(skip)]
    setters: BTreeSet<String>,
}

impl PartialEq for Bodies {
    fn eq(&self, other: &Self) -> bool {
        return self.methods == other.methods
            && self.holdings == other.holdings
            && self.rewritten == other.rewritten
            && self.declared == other.declared
            && self.functions == other.functions
            && self.hydrated == other.hydrated
            && self.reached == other.reached
            && self.handed == other.handed;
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
        self.rewritten.extend(other.rewritten);
        self.declared.extend(other.declared);
        self.functions.extend(other.functions);
        self.hydrated.extend(other.hydrated);
        self.reached.extend(other.reached);
        self.handed.extend(other.handed);
    }

    pub(crate) fn holding(&self, class: &str) -> Option<&Holding> {
        return self.holdings.get(&class.to_ascii_lowercase());
    }

    pub(crate) fn declares(&self, class: &str) -> bool {
        return self.declared.contains(&class.to_ascii_lowercase());
    }

    pub(crate) fn declares_function(&self, function: &str) -> bool {
        return self.functions.contains(&function.to_ascii_lowercase());
    }

    pub(crate) fn hydrates(&self, class: &str) -> bool {
        return self.hydrated.contains(&class.to_ascii_lowercase());
    }

    pub(crate) fn reached(&self) -> impl Iterator<Item = &Reached> {
        return self.reached.iter();
    }

    pub(crate) fn handed(&self) -> impl Iterator<Item = &Handed> {
        return self.handed.iter();
    }

    pub(crate) const fn rewritten(&self) -> &Rewritten {
        return &self.rewritten;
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

const fn member_name<'arena>(selector: &ClassLikeMemberSelector<'arena>) -> Option<&'arena [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        ClassLikeMemberSelector::Expression(selector) => {
            match selector.expression.unparenthesized() {
                Expression::Literal(Literal::String(string)) => string.value,
                _ => None,
            }
        }
        ClassLikeMemberSelector::Variable(_) | ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn literal_member(selector: &ClassLikeMemberSelector<'_>) -> Option<String> {
    return member_name(selector).map(|name| return text(name).to_ascii_lowercase());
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

fn written_targets<'arena>(
    expression: &Expression<'arena>,
    target: &mut impl FnMut(&Expression<'arena>),
) {
    match expression.unparenthesized() {
        Expression::ArrayAccess(access) => written_targets(access.array, target),
        Expression::ArrayAppend(append) => written_targets(append.array, target),
        Expression::Array(array) => written_elements(array.elements.iter(), target),
        Expression::LegacyArray(array) => written_elements(array.elements.iter(), target),
        Expression::List(list) => written_elements(list.elements.iter(), target),
        other => target(other),
    }
}

fn written_elements<'a, 'arena: 'a>(
    elements: impl Iterator<Item = &'a ArrayElement<'arena>>,
    target: &mut impl FnMut(&Expression<'arena>),
) {
    for element in elements {
        match element {
            ArrayElement::KeyValue(pair) => written_targets(pair.value, target),
            ArrayElement::Value(value) => written_targets(value.value, target),
            ArrayElement::Variadic(variadic) => written_targets(variadic.value, target),
            ArrayElement::Missing(_) => {}
        }
    }
}

fn written_into(expression: &Expression<'_>, written: &mut BTreeSet<String>) {
    written_targets(expression, &mut |target| {
        if let Some(property) = this_property(target) {
            written.insert(property);
        }
    });
}

fn written_through(expression: &Expression<'_>, constructor: bool, holding: &mut Holding) {
    written_targets(expression, &mut |target| {
        let (object, selector) = match target {
            Expression::Access(Access::Property(access)) => (access.object, &access.property),
            Expression::Access(Access::NullSafeProperty(access)) => {
                (access.object, &access.property)
            }
            _ => return,
        };
        if constructor && is_this(object.unparenthesized()) {
            return;
        }
        match literal_member_text(selector) {
            Some(property) => {
                holding.written.insert(property);
            }
            None => holding.dynamic = true,
        }
    });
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
    scopes: Vec<Scope>,
    closures: usize,
    bodies: Bodies,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl<'arena> Collector<'_, 'arena> {
    fn enter(&self, name: &mago_syntax::cst::LocalIdentifier<'_>, collecting: &mut Collecting) {
        let class = text(self.names.resolve(name).unwrap_or(name.value)).to_ascii_lowercase();
        collecting.bodies.declared.insert(class.clone());
        collecting.classes.push(Some(class));
    }

    fn enter_scope<'ast>(
        &self,
        parameters: Option<&'ast FunctionLikeParameterList<'arena>>,
        inherited: Inherited<'_, 'ast, 'arena>,
        scoped: Scoped<'ast, 'arena>,
        collecting: &mut Collecting,
    ) {
        let found = scope(self.names, parameters, inherited, scoped);
        collecting.scopes.push(found);
    }

    fn receiver(&self, object: &Expression<'_>, collecting: &Collecting) -> Option<String> {
        return match object.unparenthesized() {
            Expression::Variable(Variable::Direct(variable)) if variable.name == THIS => {
                if collecting.closures > 0 {
                    return None;
                }
                collecting.classes.last().cloned().flatten()
            }
            Expression::Variable(Variable::Direct(variable)) => collecting
                .scopes
                .last()?
                .receiver(variable.name)
                .map(str::to_owned),
            Expression::Instantiation(instantiation) => match instantiation.class {
                Expression::Identifier(class) => Some(text(self.names.get(class))),
                _ => None,
            },
            _ => None,
        };
    }

    fn class_receiver(&self, class: &Expression<'_>, collecting: &Collecting) -> Option<String> {
        return match class {
            Expression::Identifier(class) => Some(text(self.names.get(class))),
            Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_) => {
                collecting.classes.last().cloned().flatten()
            }
            _ => None,
        };
    }

    fn unserialized(&self, arguments: &ArgumentList<'_>, bodies: &mut Bodies) {
        let mut options = None;
        for (position, argument) in arguments.arguments.iter().enumerate() {
            if spread(argument) {
                bodies.rewritten = Rewritten::Any;
                return;
            }
            let slot = Slot::of(position, argument);
            if slot.binds(1, OPTIONS, false) {
                options = Some(argument_value(argument));
            } else if !slot.binds(0, UNSERIALIZED_DATA, false) {
                bodies.rewritten = Rewritten::Any;
                return;
            }
        }
        match options.and_then(allowed_classes) {
            Some(Allowed::None) => {}
            Some(Allowed::Listed(classes)) => {
                for class in classes {
                    let Some(class) = class_or_string(self.names, class) else {
                        bodies.rewritten = Rewritten::Any;
                        return;
                    };
                    bodies.hydrated.insert(class_key(&class));
                }
            }
            None => bodies.rewritten = Rewritten::Any,
        }
    }
}

enum Allowed<'ast, 'arena> {
    None,
    Listed(Vec<&'ast Expression<'arena>>),
}

fn allowed_classes<'ast, 'arena>(
    options: &'ast Expression<'arena>,
) -> Option<Allowed<'ast, 'arena>> {
    let elements = match options.unparenthesized() {
        Expression::Array(array) => &array.elements,
        Expression::LegacyArray(array) => &array.elements,
        _ => return None,
    };
    let mut allowed = None;
    for element in elements {
        let ArrayElement::KeyValue(pair) = element else {
            return None;
        };
        let Expression::Literal(Literal::String(LiteralString {
            value: Some(key), ..
        })) = pair.key.unparenthesized()
        else {
            return None;
        };
        if !key.eq_ignore_ascii_case(ALLOWED_CLASSES) {
            continue;
        }
        allowed = Some(match pair.value.unparenthesized() {
            Expression::Literal(Literal::False(_)) => Allowed::None,
            Expression::Array(array) => Allowed::Listed(listed(&array.elements)?),
            Expression::LegacyArray(array) => Allowed::Listed(listed(&array.elements)?),
            _ => return None,
        });
    }
    return allowed;
}

fn listed<'ast, 'arena>(
    elements: &'ast mago_syntax::cst::TokenSeparatedSequence<'arena, ArrayElement<'arena>>,
) -> Option<Vec<&'ast Expression<'arena>>> {
    return elements
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::Value(value) => Some(value.value),
                _ => None,
            };
        })
        .collect();
}

const fn spread(argument: &Argument<'_>) -> bool {
    return matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some());
}

fn rewriting_name(name: &[u8]) -> bool {
    return REFLECTIVE_WRITES
        .iter()
        .chain(HYDRATORS.iter())
        .any(|rewriter| return name.eq_ignore_ascii_case(rewriter.as_bytes()));
}

fn reach(receiver: Option<String>, method: &ClassLikeMemberSelector<'_>, bodies: &mut Bodies) {
    if !rewriting_member(method) {
        return;
    }
    match receiver {
        Some(class) => {
            bodies.reached.insert(Reached {
                class: class_key(&class),
                method: literal_member(method),
            });
        }
        None => bodies.rewritten = Rewritten::Any,
    }
}

fn rewriting_member(method: &ClassLikeMemberSelector<'_>) -> bool {
    return member_name(method).is_none_or(rewriting_name);
}

fn class_key(class: &str) -> String {
    return class.trim_start_matches('\\').to_ascii_lowercase();
}

fn hand_method(
    receiver: Option<&str>,
    method: &ClassLikeMemberSelector<'_>,
    arguments: &ArgumentList<'_>,
    collecting: &mut Collecting,
) {
    let Some(method) = literal_member(method) else {
        return;
    };
    let callee = Callee::Method {
        class: receiver.map(class_key),
        method,
    };
    hand(&callee, arguments, collecting);
}

fn hand(callee: &Callee, arguments: &ArgumentList<'_>, collecting: &mut Collecting) {
    for (position, argument) in arguments.arguments.iter().enumerate() {
        let passed = if spread(argument) {
            Passed::Spread
        } else {
            let value = argument_value(argument);
            if matches!(value.unparenthesized(), Expression::Literal(_))
                || spelled(value, collecting.scopes.last())
            {
                continue;
            }
            Passed::Slot(Slot::of(position, argument))
        };
        collecting.bodies.handed.insert(Handed {
            callee: callee.clone(),
            passed,
        });
    }
}

fn spelled(callable: &Expression<'_>, scope: Option<&Scope>) -> bool {
    return match callable.unparenthesized() {
        Expression::Closure(_)
        | Expression::ArrowFunction(_)
        | Expression::PartialApplication(_)
        | Expression::Instantiation(_)
        | Expression::Literal(Literal::String(_)) => true,
        Expression::Variable(Variable::Direct(variable)) => {
            variable.name == THIS
                || scope.is_some_and(|scope| return scope.calls_closure(variable.name))
        }
        Expression::Array(array) => spelled_pair(&array.elements),
        Expression::LegacyArray(array) => spelled_pair(&array.elements),
        _ => false,
    };
}

fn spelled_pair(elements: &mago_syntax::cst::TokenSeparatedSequence<'_, ArrayElement<'_>>) -> bool {
    let mut values = elements.iter();
    return matches!(
        (values.next(), values.next(), values.next()),
        (
            Some(ArrayElement::Value(_)),
            Some(ArrayElement::Value(method)),
            None,
        ) if matches!(method.value.unparenthesized(), Expression::Literal(Literal::String(_)))
    );
}

fn trailing_callables_named(
    function: &str,
    arguments: &ArgumentList<'_>,
    scope: Option<&Scope>,
) -> bool {
    let Some(&(_, count)) = TRAILING_CALLABLES
        .iter()
        .find(|(trailing, _)| return *trailing == function)
    else {
        return false;
    };
    return arguments.arguments.iter().any(spread)
        || arguments
            .arguments
            .iter()
            .rev()
            .take(count)
            .any(|argument| return !spelled(argument_value(argument), scope));
}

fn callback<'ast, 'arena>(
    arguments: &'ast ArgumentList<'arena>,
    position: usize,
) -> Option<&'ast Expression<'arena>> {
    return arguments
        .arguments
        .iter()
        .enumerate()
        .find(|(at, argument)| return Slot::of(*at, argument).binds(position, CALLBACK, false))
        .map(|(_, argument)| return argument_value(argument));
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        self.enter(&class.name, collecting);
    }

    fn walk_in_interface(&self, interface: &'ast Interface<'arena>, collecting: &mut Collecting) {
        collecting.bodies.declared.insert(
            text(
                self.names
                    .resolve(&interface.name)
                    .unwrap_or(interface.name.value),
            )
            .to_ascii_lowercase(),
        );
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.bodies.functions.insert(
            text(
                self.names
                    .resolve(&function.name)
                    .unwrap_or(function.name.value),
            )
            .to_ascii_lowercase(),
        );
        self.enter_scope(
            Some(&function.parameter_list),
            Inherited::Nothing,
            Scoped::Block(&function.body),
            collecting,
        );
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting
            .bodies
            .rewritten
            .holding(writes(|held| HeldWalker.walk_block(&closure.body, held)));
        let outer = collecting.scopes.last().cloned().unwrap_or_default();
        collecting.closures = collecting.closures.saturating_add(1);
        self.enter_scope(
            Some(&closure.parameter_list),
            Inherited::Used(&outer, closure.use_clause.as_ref()),
            Scoped::Block(&closure.body),
            collecting,
        );
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
        collecting.closures = collecting.closures.saturating_sub(1);
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.bodies.rewritten.holding(writes(|held| {
            HeldWalker.walk_expression(arrow.expression, held);
        }));
        let outer = collecting.scopes.last().cloned().unwrap_or_default();
        collecting.closures = collecting.closures.saturating_add(1);
        self.enter_scope(
            Some(&arrow.parameter_list),
            Inherited::Captured(&outer),
            Scoped::Expression(arrow.expression),
            collecting,
        );
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
        collecting.closures = collecting.closures.saturating_sub(1);
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        let receiver = self.receiver(call.object, collecting);
        hand_method(
            receiver.as_deref(),
            &call.method,
            &call.argument_list,
            collecting,
        );
        reach(receiver, &call.method, &mut collecting.bodies);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let receiver = self.receiver(call.object, collecting);
        hand_method(
            receiver.as_deref(),
            &call.method,
            &call.argument_list,
            collecting,
        );
        reach(receiver, &call.method, &mut collecting.bodies);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let from_callable = literal_member(&call.method).as_deref() == Some(FROM_CALLABLE)
            && callback(&call.argument_list, 0)
                .is_some_and(|callable| return !spelled(callable, collecting.scopes.last()));
        if from_callable {
            collecting.bodies.rewritten = Rewritten::Any;
        }
        let receiver = self.class_receiver(call.class, collecting);
        hand_method(
            receiver.as_deref(),
            &call.method,
            &call.argument_list,
            collecting,
        );
        reach(receiver, &call.method, &mut collecting.bodies);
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
        match &method.body {
            MethodBody::Concrete(block) => self.enter_scope(
                Some(&method.parameter_list),
                Inherited::Nothing,
                Scoped::Block(block),
                collecting,
            ),
            MethodBody::Abstract(_) => collecting.scopes.push(Scope::default()),
        }
        let Some(scope) = collecting.classes.last() else {
            return;
        };
        let MethodBody::Concrete(block) = &method.body else {
            return;
        };
        let Some(class) = scope.clone() else {
            collecting
                .bodies
                .rewritten
                .holding(held(block, false, false));
            return;
        };
        if let Some(body) = summarize(method) {
            let key = (class.clone(), text(method.name.value).to_ascii_lowercase());
            collecting.bodies.insert(key, body);
        }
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
        collecting
            .bodies
            .holdings
            .entry(class)
            .or_default()
            .extend(held(block, constructor, delegates));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
    }

    fn walk_in_property_hook(&self, _: &'ast PropertyHook<'arena>, collecting: &mut Collecting) {
        collecting.scopes.push(Scope::default());
    }

    fn walk_out_property_hook(&self, _: &'ast PropertyHook<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, collecting: &mut Collecting) {
        let (Expression::Identifier(identifier), Some(name)) =
            (call.function, function_name(call.function))
        else {
            if !spelled(call.function, collecting.scopes.last()) {
                collecting.bodies.rewritten = Rewritten::Any;
            }
            return;
        };
        if UNSERIALIZERS
            .iter()
            .any(|unserializer| return name.eq_ignore_ascii_case(unserializer))
        {
            self.unserialized(&call.argument_list, &mut collecting.bodies);
            return;
        }
        let function = short_name(&text(self.names.get(identifier))).to_ascii_lowercase();
        if uopz(function.as_bytes())
            || trailing_callables_named(&function, &call.argument_list, collecting.scopes.last())
        {
            collecting.bodies.rewritten = Rewritten::Any;
            return;
        }
        hand(&Callee::Function(function), &call.argument_list, collecting);
        if !names_clone(call.function) {
            return;
        }
        for (position, argument) in call.argument_list.arguments.iter().enumerate() {
            if let Argument::Positional(positional) = argument
                && positional.ellipsis.is_some()
            {
                collecting.bodies.rewritten = Rewritten::Any;
                return;
            }
            if !Slot::of(position, argument).binds(0, CLONED_OBJECT, false) {
                cloned_with(argument_value(argument), &mut collecting.bodies.rewritten);
            }
        }
    }

    fn walk_in_partial_application(
        &self,
        partial: &'ast PartialApplication<'arena>,
        collecting: &mut Collecting,
    ) {
        let rewrites = match partial {
            PartialApplication::Function(partial) => function_name(partial.function).map_or_else(
                || return !spelled(partial.function, collecting.scopes.last()),
                rewriting_function,
            ),
            PartialApplication::Method(partial) => {
                let receiver = self.receiver(partial.object, collecting);
                reach(receiver, &partial.method, &mut collecting.bodies);
                false
            }
            PartialApplication::StaticMethod(partial) => {
                let receiver = self.class_receiver(partial.class, collecting);
                reach(receiver, &partial.method, &mut collecting.bodies);
                false
            }
        };
        if rewrites {
            collecting.bodies.rewritten = Rewritten::Any;
        }
    }

    fn walk_class_like_member_selector(
        &self,
        selector: &'ast ClassLikeMemberSelector<'arena>,
        collecting: &mut Collecting,
    ) {
        if member_name(selector).is_none() {
            walk_class_like_member_selector(self, selector, collecting);
        }
    }

    fn walk_in_literal_string(
        &self,
        string: &'ast LiteralString<'arena>,
        collecting: &mut Collecting,
    ) {
        if string.value.is_some_and(|value| {
            let named = value.strip_prefix(b"\\").unwrap_or(value);
            let member = named
                .windows(STATIC_CALLBACK.len())
                .rposition(|window| return window == STATIC_CALLBACK)
                .and_then(|at| return named.get(at.saturating_add(STATIC_CALLBACK.len())..));
            return [Some(named), member]
                .into_iter()
                .flatten()
                .any(|name| return rewriting_function(name) || rewriting_name(name));
        }) {
            collecting.bodies.rewritten = Rewritten::Any;
        }
    }
}

fn names_clone(function: &Expression<'_>) -> bool {
    return function_name(function).is_some_and(|name| return name.eq_ignore_ascii_case(CLONE));
}

fn rewriting_function(name: &[u8]) -> bool {
    return name.eq_ignore_ascii_case(CLONE)
        || uopz(name)
        || UNSERIALIZERS
            .iter()
            .any(|unserializer| return name.eq_ignore_ascii_case(unserializer));
}

fn uopz(name: &[u8]) -> bool {
    return name
        .get(..UOPZ.len())
        .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(UOPZ));
}

fn cloned_with(properties: &Expression<'_>, rewritten: &mut Rewritten) {
    let elements = match properties.unparenthesized() {
        Expression::Array(array) => &array.elements,
        Expression::LegacyArray(array) => &array.elements,
        _ => {
            *rewritten = Rewritten::Any;
            return;
        }
    };
    for element in elements {
        match element {
            ArrayElement::KeyValue(pair) => match pair.key.unparenthesized() {
                Expression::Literal(Literal::String(LiteralString {
                    value: Some(name), ..
                })) => rewritten.name(text(name)),
                Expression::Literal(Literal::Integer(_)) => {}
                _ => *rewritten = Rewritten::Any,
            },
            ArrayElement::Variadic(_) => *rewritten = Rewritten::Any,
            ArrayElement::Value(_) | ArrayElement::Missing(_) => {}
        }
    }
}

fn held(block: &mago_syntax::cst::Block<'_>, constructor: bool, delegates: bool) -> Holding {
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
    return held.holding;
}

fn writes(walk: impl FnOnce(&mut Held)) -> Holding {
    let mut held = Held {
        constructor: false,
        holding: Holding::default(),
        receivers: BTreeSet::new(),
    };
    walk(&mut held);
    return held.holding;
}

struct Held {
    constructor: bool,
    holding: Holding,
    receivers: BTreeSet<(u32, u32)>,
}

struct HeldWalker;

impl HeldWalker {
    fn written(expression: &Expression<'_>, held: &mut Held) {
        written_through(expression, held.constructor, &mut held.holding);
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
    return member_name(selector).map(text);
}

pub(super) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Bodies {
    let mut collecting = Collecting::default();
    let collector = Collector { names };
    collector.enter_scope(
        None,
        Inherited::Nothing,
        Scoped::Program(program),
        &mut collecting,
    );
    collector.walk_program(program, &mut collecting);
    return collecting.bodies;
}
