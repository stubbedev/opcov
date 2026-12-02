use std::collections::{BTreeMap, BTreeSet};

use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, ArgumentList, ArrayElement, ArrowFunction, BinaryOperator, Call, Class,
    ClassLikeMemberSelector, Closure, Enum, Expression, Function, FunctionLikeParameterList,
    Method, MethodBody, MethodCall, NullSafeMethodCall, PartialApplication, Program, Statement,
    StaticMethodCall, Trait, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::binding::Closed;
use crate::syntax::{
    Callback as Text, argument_value, callable_pair, callback, class_or_string, hint_classes,
    is_this, string_literal,
};
use crate::target::Resolution;

mod authenticated;
mod configuration;
mod families;
mod resolved;

pub(crate) use authenticated::Authenticated;
pub(crate) use configuration::Base;
pub(crate) use families::Family;
pub(crate) use resolved::{
    Certainty, Chosen, Containers, Inputs, Loading, Phase, Reach, Reached, Registrations,
    Selection, Stores, mixed_in, store,
};

const MACRO: &[u8] = b"macro";
const MIXIN: &[u8] = b"mixin";
const BOOTING: [&[u8]; 2] = [b"booting", b"booted"];
const PROVIDES: &[u8] = b"provides";
const WHEN: &[u8] = b"when";
const DEFAULTS: [&[u8]; 2] = [b"getDefaultDriver", b"getDefaultInstance"];
const INSTANCE_CONFIG: &[u8] = b"getInstanceConfig";
const CONFIG_FUNCTION: &[u8] = b"config";
const CONFIG_PROPERTY: &[u8] = b"config";
const GET: &[u8] = b"get";
const MAKE: &[u8] = b"make";
const RESOLVING_FUNCTIONS: [&[u8]; 2] = [b"app", b"resolve"];
const INVOKE: &str = "__invoke";
const APPLICATION_CONTRACT: &str = "Illuminate\\Contracts\\Foundation\\Application";
const EXTENSIONS: [(&[u8], Extension); 4] = [
    (b"extend", Extension::Driver),
    (b"addConnector", Extension::Connector),
    (b"viaRequest", Extension::RequestGuard),
    (b"provider", Extension::UserProvider),
];
const HANDLERS: [(&[u8], Handling, Typing); 13] = [
    (b"reportable", Handling::Report, Typing::FirstParameter),
    (b"report", Handling::Report, Typing::FirstParameter),
    (b"renderable", Handling::Render, Typing::FirstParameter),
    (b"render", Handling::Render, Typing::FirstParameter),
    (b"map", Handling::Both, Typing::FirstParameter),
    (b"throttle", Handling::Report, Typing::FirstParameter),
    (b"throttleUsing", Handling::Report, Typing::FirstParameter),
    (b"context", Handling::Report, Typing::Any),
    (b"buildContextUsing", Handling::Report, Typing::Any),
    (b"dontReportWhen", Handling::Report, Typing::Any),
    (b"respond", Handling::Render, Typing::Any),
    (b"respondUsing", Handling::Render, Typing::Any),
    (b"shouldRenderJsonWhen", Handling::Render, Typing::Any),
];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Owner {
    pub(crate) class: String,
    pub(crate) method: String,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Origin {
    Member(Owner),
    Function(String),
    Script,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Receiver {
    Class(String),
    Property { class: String, property: String },
    Container(String),
    Unknown,
}

impl Receiver {
    fn class(&self) -> Option<&str> {
        return match self {
            Self::Class(class) => Some(class),
            Self::Property { .. } | Self::Container(_) | Self::Unknown => None,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Through {
    Class,
    Instance,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Name {
    Literal(String),
    Config(String),
    Unknown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Callable {
    first: u32,
    last: u32,
}

impl Callable {
    pub(crate) const fn new(first: u32, last: u32) -> Self {
        return Self { first, last };
    }

    pub(crate) fn touches(self, changed: &[(u32, u32)]) -> bool {
        return changed
            .iter()
            .any(|(first, last)| return *first <= self.last && self.first <= *last);
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Runs {
    Closure(Closed),
    Method { class: String, method: String },
    Unknown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Extension {
    Driver,
    Connector,
    RequestGuard,
    UserProvider,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Handling {
    Report,
    Render,
    Both,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Typing {
    FirstParameter,
    Any,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Handled {
    Declared(Vec<String>),
    Untyped,
    Any,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Registers {
    Macro {
        receiver: Receiver,
        through: Through,
        name: Name,
        runs: Runs,
    },
    Mixin {
        receiver: Receiver,
        through: Through,
        mixin: Option<String>,
    },
    Extension {
        receiver: Receiver,
        extension: Extension,
        name: Name,
        runs: Runs,
    },
    Exception {
        receiver: Receiver,
        handling: Handling,
        handled: Handled,
        runs: Runs,
    },
    Booting {
        runs: Runs,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Registration {
    pub(crate) origin: Origin,
    pub(crate) registers: Registers,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum DefaultDriver {
    Config(String),
    Literal(String),
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Collected {
    registrations: BTreeSet<Registration>,
    provides: BTreeMap<String, Vec<String>>,
    when: BTreeMap<String, Vec<String>>,
    defaults: BTreeMap<String, DefaultDriver>,
    instances: BTreeMap<String, String>,
}

impl Collected {
    pub(crate) fn extend(&mut self, other: Self) {
        self.registrations.extend(other.registrations);
        self.provides.extend(other.provides);
        self.when.extend(other.when);
        self.defaults.extend(other.defaults);
        self.instances.extend(other.instances);
    }

    pub(crate) fn registrations(&self) -> impl Iterator<Item = &Registration> {
        return self.registrations.iter();
    }

    pub(crate) fn macro_closures(&self) -> impl Iterator<Item = (&str, Closed)> {
        return self.registrations.iter().filter_map(|registration| {
            let Registers::Macro {
                name: Name::Literal(name),
                runs: Runs::Closure(closed),
                ..
            } = &registration.registers
            else {
                return None;
            };
            return Some((name.as_str(), *closed));
        });
    }

    pub(crate) fn macros_naming(
        &self,
        name: &str,
        mixes: impl Fn(&str) -> bool,
    ) -> Vec<(Option<String>, Resolution)> {
        return self
            .registrations
            .iter()
            .filter_map(|registration| {
                let (receiver, through, sure) = match &registration.registers {
                    Registers::Macro {
                        receiver,
                        through,
                        name: Name::Literal(named),
                        ..
                    } => (
                        receiver,
                        through,
                        (named == name).then_some(Resolution::Typed)?,
                    ),
                    Registers::Mixin {
                        receiver,
                        through,
                        mixin: Some(mixin),
                    } => (
                        receiver,
                        through,
                        mixes(mixin).then_some(Resolution::Typed)?,
                    ),
                    Registers::Macro {
                        receiver, through, ..
                    }
                    | Registers::Mixin {
                        receiver, through, ..
                    } => (receiver, through, Resolution::ByName),
                    Registers::Extension { .. }
                    | Registers::Exception { .. }
                    | Registers::Booting { .. } => return None,
                };
                let holder = match through {
                    Through::Class => receiver.class().map(str::to_owned),
                    Through::Instance => None,
                };
                return Some((holder, sure));
            })
            .collect();
    }
}

#[derive(Default)]
struct Collecting {
    collected: Collected,
    classes: Vec<Option<Declared>>,
    method: Option<String>,
    functions: Vec<String>,
    scopes: Vec<BTreeMap<String, String>>,
}

struct Declared {
    name: String,
    parent: Option<String>,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Collected {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.collected;
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

const fn selected<'a>(selector: &'a ClassLikeMemberSelector<'_>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn nth<'a, 'arena>(
    arguments: &'a ArgumentList<'arena>,
    position: usize,
) -> Option<&'a Expression<'arena>> {
    return arguments.arguments.get(position).map(argument_value);
}

fn returned<'a, 'arena>(method: &'a Method<'arena>) -> Option<&'a Expression<'arena>> {
    let MethodBody::Concrete(block) = &method.body else {
        return None;
    };
    return block.statements.iter().find_map(|statement| {
        return match statement {
            Statement::Return(returned) => returned.value,
            _ => None,
        };
    });
}

impl Collector<'_, '_> {
    fn parameters(
        &self,
        list: &FunctionLikeParameterList<'_>,
        collecting: &Collecting,
    ) -> BTreeMap<String, String> {
        let own = Self::current(collecting).map(|class| return class.name.as_str());
        return list
            .parameters
            .iter()
            .filter_map(|parameter| {
                let mut found = Vec::new();
                hint_classes(self.names, parameter.hint.as_ref()?, own, &mut found);
                let [class] = found.as_slice() else {
                    return None;
                };
                return Some((text(parameter.variable.name), class.clone()));
            })
            .collect();
    }

    fn current(collecting: &Collecting) -> Option<&Declared> {
        return collecting.classes.last().and_then(Option::as_ref);
    }

    fn origin(collecting: &Collecting) -> Option<Origin> {
        if let Some(function) = collecting.functions.last() {
            return Some(Origin::Function(function.clone()));
        }
        return match (collecting.classes.last(), &collecting.method) {
            (None, _) => Some(Origin::Script),
            (Some(Some(class)), Some(method)) => Some(Origin::Member(Owner {
                class: class.name.clone(),
                method: method.clone(),
            })),
            (Some(_), _) => None,
        };
    }

    fn class_of(&self, expression: &Expression<'_>, collecting: &Collecting) -> Option<String> {
        let current = Self::current(collecting);
        return match expression.unparenthesized() {
            Expression::Identifier(identifier) => Some(text(self.names.get(identifier))),
            Expression::Self_(_) | Expression::Static(_) => {
                current.map(|class| return class.name.clone())
            }
            Expression::Parent(_) => current.and_then(|class| return class.parent.clone()),
            _ => None,
        };
    }

    fn container_key(&self, expression: &Expression<'_>) -> Option<String> {
        return class_or_string(self.names, expression.unparenthesized());
    }

    fn receiver(&self, expression: &Expression<'_>, collecting: &Collecting) -> Receiver {
        let expression = expression.unparenthesized();
        if let Some(class) = self.class_of(expression, collecting) {
            return Receiver::Class(class);
        }
        if is_this(expression) {
            return Self::current(collecting).map_or(Receiver::Unknown, |class| {
                return Receiver::Class(class.name.clone());
            });
        }
        return match expression {
            Expression::Variable(Variable::Direct(variable)) => collecting
                .scopes
                .last()
                .and_then(|scope| return scope.get(&text(variable.name)))
                .map_or(Receiver::Unknown, |class| {
                    return Receiver::Class(class.clone());
                }),
            Expression::Access(Access::Property(access)) if is_this(access.object) => {
                match (Self::current(collecting), selected(&access.property)) {
                    (Some(class), Some(property)) => Receiver::Property {
                        class: class.name.clone(),
                        property: text(property),
                    },
                    _ => Receiver::Unknown,
                }
            }
            Expression::ArrayAccess(access) => self
                .container_key(access.index)
                .map_or(Receiver::Unknown, Receiver::Container),
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(function) = call.function else {
                    return Receiver::Unknown;
                };
                let name = self.names.get(function);
                let resolves = RESOLVING_FUNCTIONS
                    .iter()
                    .any(|resolving| return name.eq_ignore_ascii_case(resolving));
                if !resolves {
                    return Receiver::Unknown;
                }
                nth(&call.argument_list, 0).map_or_else(
                    || return Receiver::Class(APPLICATION_CONTRACT.to_owned()),
                    |argument| {
                        return self
                            .container_key(argument)
                            .map_or(Receiver::Unknown, Receiver::Container);
                    },
                )
            }
            Expression::Call(Call::Method(call))
                if selected(&call.method)
                    .is_some_and(|method| return method.eq_ignore_ascii_case(MAKE)) =>
            {
                nth(&call.argument_list, 0)
                    .and_then(|argument| return self.container_key(argument))
                    .map_or(Receiver::Unknown, Receiver::Container)
            }
            Expression::Call(Call::StaticMethod(call))
                if selected(&call.method)
                    .is_some_and(|method| return method.eq_ignore_ascii_case(MAKE)) =>
            {
                nth(&call.argument_list, 0)
                    .and_then(|argument| return self.container_key(argument))
                    .map_or(Receiver::Unknown, Receiver::Container)
            }
            _ => Receiver::Unknown,
        };
    }

    fn name(&self, expression: Option<&Expression<'_>>) -> Name {
        let Some(expression) = expression.map(Expression::unparenthesized) else {
            return Name::Unknown;
        };
        if let Some(literal) = string_literal(expression) {
            return Name::Literal(literal);
        }
        return self
            .config_key(expression)
            .map_or(Name::Unknown, Name::Config);
    }

    fn configuration(expression: &Expression<'_>) -> bool {
        return match expression.unparenthesized() {
            Expression::Access(Access::Property(access)) => {
                is_this(access.object)
                    && selected(&access.property).is_some_and(|property| {
                        return property.eq_ignore_ascii_case(CONFIG_PROPERTY);
                    })
            }
            Expression::ArrayAccess(access) => string_literal(access.index)
                .is_some_and(|key| return key.as_bytes().eq_ignore_ascii_case(CONFIG_FUNCTION)),
            _ => false,
        };
    }

    fn config_argument<'a, 'arena>(
        &self,
        expression: &'a Expression<'arena>,
    ) -> Option<&'a Expression<'arena>> {
        return match expression.unparenthesized() {
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(function) = call.function else {
                    return None;
                };
                if !self
                    .names
                    .get(function)
                    .eq_ignore_ascii_case(CONFIG_FUNCTION)
                {
                    return None;
                }
                nth(&call.argument_list, 0)
            }
            Expression::Call(Call::Method(call)) => {
                let getting = selected(&call.method)
                    .is_some_and(|method| return method.eq_ignore_ascii_case(GET));
                (getting && Self::configuration(call.object))
                    .then(|| return nth(&call.argument_list, 0))
                    .flatten()
            }
            Expression::ArrayAccess(access) => {
                Self::configuration(access.array).then_some(access.index)
            }
            _ => None,
        };
    }

    fn config_key(&self, expression: &Expression<'_>) -> Option<String> {
        return self.config_argument(expression).and_then(string_literal);
    }

    fn config_prefix(&self, expression: &Expression<'_>) -> Option<String> {
        let Expression::Binary(binary) = self.config_argument(expression)?.unparenthesized() else {
            return None;
        };
        if !matches!(binary.operator, BinaryOperator::StringConcat(_)) {
            return None;
        }
        return string_literal(binary.lhs)
            .and_then(|prefix| return prefix.strip_suffix('.').map(str::to_owned));
    }

    fn runs(&self, expression: Option<&Expression<'_>>, collecting: &Collecting) -> Runs {
        let Some(expression) = expression.map(Expression::unparenthesized) else {
            return Runs::Unknown;
        };
        let method = |class: Option<String>, method: Option<&[u8]>| {
            return match (class, method) {
                (Some(class), Some(method)) => Runs::Method {
                    class,
                    method: text(method),
                },
                _ => Runs::Unknown,
            };
        };
        let this = || return Self::current(collecting).map(|class| return class.name.clone());
        return match expression {
            Expression::Closure(_) | Expression::ArrowFunction(_) => {
                Runs::Closure(Closed::of(expression.span()))
            }
            Expression::Instantiation(instantiation) => method(
                self.class_of(instantiation.class, collecting),
                Some(INVOKE.as_bytes()),
            ),
            Expression::PartialApplication(PartialApplication::Method(partial))
                if is_this(partial.object) =>
            {
                method(this(), selected(&partial.method))
            }
            Expression::PartialApplication(PartialApplication::StaticMethod(partial)) => method(
                self.class_of(partial.class, collecting),
                selected(&partial.method),
            ),
            other => {
                if let Some((holder, called)) = callable_pair(other) {
                    let class = if is_this(holder) {
                        this()
                    } else {
                        class_or_string(self.names, holder)
                    };
                    return method(class, string_literal(called).as_deref().map(str::as_bytes));
                }
                match string_literal(other).as_deref().map(callback) {
                    Some(
                        Text::Static {
                            class,
                            method: called,
                        }
                        | Text::Instance {
                            class,
                            method: called,
                        },
                    ) => method(Some(class.to_owned()), Some(called.as_bytes())),
                    Some(Text::Function(_)) | None => Runs::Unknown,
                }
            }
        };
    }

    fn handled(&self, expression: Option<&Expression<'_>>, collecting: &Collecting) -> Handled {
        let Some(
            Expression::Closure(Closure {
                parameter_list: list,
                ..
            })
            | Expression::ArrowFunction(ArrowFunction {
                parameter_list: list,
                ..
            }),
        ) = expression.map(Expression::unparenthesized)
        else {
            return Handled::Untyped;
        };
        let Some(hint) = list
            .parameters
            .first()
            .and_then(|first| return first.hint.as_ref())
        else {
            return Handled::Untyped;
        };
        let mut found = Vec::new();
        hint_classes(
            self.names,
            hint,
            Self::current(collecting).map(|class| return class.name.as_str()),
            &mut found,
        );
        if found.is_empty() {
            return Handled::Untyped;
        }
        return Handled::Declared(found);
    }

    fn mixin(
        &self,
        expression: Option<&Expression<'_>>,
        collecting: &Collecting,
    ) -> Option<String> {
        let expression = expression?.unparenthesized();
        if let Expression::Instantiation(instantiation) = expression {
            return self.class_of(instantiation.class, collecting);
        }
        return class_or_string(self.names, expression);
    }

    fn call(
        &self,
        through: Through,
        receiver: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        collecting: &mut Collecting,
    ) {
        let Some(method) = selected(selector) else {
            return;
        };
        let registers = if method.eq_ignore_ascii_case(MACRO) {
            Registers::Macro {
                receiver: self.receiver(receiver, collecting),
                through,
                name: self.name(nth(arguments, 0)),
                runs: self.runs(nth(arguments, 1), collecting),
            }
        } else if method.eq_ignore_ascii_case(MIXIN) {
            Registers::Mixin {
                receiver: self.receiver(receiver, collecting),
                through,
                mixin: self.mixin(nth(arguments, 0), collecting),
            }
        } else if let Some((_, extension)) = EXTENSIONS
            .iter()
            .find(|(name, _)| return method.eq_ignore_ascii_case(name))
        {
            let runs = self.runs(nth(arguments, 1), collecting);
            if runs == Runs::Unknown {
                return;
            }
            Registers::Extension {
                receiver: self.receiver(receiver, collecting),
                extension: *extension,
                name: self.name(nth(arguments, 0)),
                runs,
            }
        } else if BOOTING
            .iter()
            .any(|booting| return method.eq_ignore_ascii_case(booting))
        {
            let runs = self.runs(nth(arguments, 0), collecting);
            if !matches!(runs, Runs::Method { .. }) {
                return;
            }
            Registers::Booting { runs }
        } else if let Some((_, handling, typing)) = HANDLERS
            .iter()
            .find(|(name, _, _)| return method.eq_ignore_ascii_case(name))
        {
            let callback = nth(arguments, 0);
            let runs = self.runs(callback, collecting);
            if runs == Runs::Unknown {
                return;
            }
            Registers::Exception {
                receiver: self.receiver(receiver, collecting),
                handling: *handling,
                handled: match typing {
                    Typing::FirstParameter => self.handled(callback, collecting),
                    Typing::Any => Handled::Any,
                },
                runs,
            }
        } else {
            return;
        };
        let Some(origin) = Self::origin(collecting) else {
            return;
        };
        collecting
            .collected
            .registrations
            .insert(Registration { origin, registers });
    }

    fn listed(&self, value: &Expression<'_>) -> Option<Vec<String>> {
        return super::providers::elements(value)?
            .iter()
            .map(|element| {
                return match element {
                    ArrayElement::Value(value) => class_or_string(self.names, value.value),
                    ArrayElement::KeyValue(_)
                    | ArrayElement::Variadic(_)
                    | ArrayElement::Missing(_) => None,
                };
            })
            .collect();
    }

    fn declared(&self, method: &Method<'_>, collecting: &mut Collecting) {
        let Some(class) = Self::current(collecting).map(|class| return class.name.clone()) else {
            return;
        };
        let Some(value) = returned(method) else {
            return;
        };
        if method.name.value.eq_ignore_ascii_case(PROVIDES) {
            if let Some(services) = self.listed(value) {
                collecting.collected.provides.insert(class, services);
            }
        } else if method.name.value.eq_ignore_ascii_case(WHEN) {
            if let Some(events) = self.listed(value) {
                collecting.collected.when.insert(class, events);
            }
        } else if method.name.value.eq_ignore_ascii_case(INSTANCE_CONFIG) {
            if let Some(prefix) = self.config_prefix(value) {
                collecting.collected.instances.insert(class, prefix);
            }
        } else if DEFAULTS
            .iter()
            .any(|default| return method.name.value.eq_ignore_ascii_case(default))
        {
            let default = string_literal(value)
                .map(DefaultDriver::Literal)
                .or_else(|| return self.config_key(value).map(DefaultDriver::Config));
            if let Some(default) = default {
                collecting.collected.defaults.insert(class, default);
            }
        }
    }

    fn enter_class(
        &self,
        name: &mago_syntax::cst::LocalIdentifier<'_>,
        parent: Option<String>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(Some(Declared {
            name: text(self.names.resolve(name).unwrap_or(name.value)),
            parent,
        }));
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        let parent = class
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map(|parent| return text(self.names.get(parent)));
        self.enter_class(&class.name, parent, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collecting: &mut Collecting) {
        self.enter_class(&used.name, None, collecting);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, collecting: &mut Collecting) {
        self.enter_class(&enumeration.name, None, collecting);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = Some(text(method.name.value));
        collecting
            .scopes
            .push(self.parameters(&method.parameter_list, collecting));
        self.declared(method, collecting);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = None;
        collecting.scopes.pop();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.functions.push(text(
            self.names
                .resolve(&function.name)
                .unwrap_or(function.name.value),
        ));
        collecting
            .scopes
            .push(self.parameters(&function.parameter_list, collecting));
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.functions.pop();
        collecting.scopes.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting
            .scopes
            .push(self.parameters(&closure.parameter_list, collecting));
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        let mut scope = collecting.scopes.last().cloned().unwrap_or_default();
        scope.extend(self.parameters(&arrow.parameter_list, collecting));
        collecting.scopes.push(scope);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.scopes.pop();
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        self.call(
            Through::Instance,
            call.object,
            &call.method,
            &call.argument_list,
            collecting,
        );
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        self.call(
            Through::Instance,
            call.object,
            &call.method,
            &call.argument_list,
            collecting,
        );
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        self.call(
            Through::Class,
            call.class,
            &call.method,
            &call.argument_list,
            collecting,
        );
    }
}
