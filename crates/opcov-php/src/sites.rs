mod contained;

use std::collections::{BTreeMap, BTreeSet};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::{build_synthetic_name, get_anonymous_class_name};
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrowFunction, Assignment, AssignmentOperator,
    Binary, BinaryOperator, Class, ClassConstantAccess, ClassLikeConstantSelector,
    ClassLikeMemberSelector, Closure, CompositeString, ConstantAccess, Echo, EchoTag,
    EmptyConstruct, Enum, Expression, Function, FunctionCall, FunctionLikeParameterList,
    FunctionPartialApplication, Identifier, Instantiation, IssetConstruct, Literal,
    LocalIdentifier, Method, MethodBody, MethodCall, MethodPartialApplication, ModifierSequenceExt,
    NullSafeMethodCall, NullSafePropertyAccess, PartialArgument, PartialArgumentList, Pipe,
    PrintConstruct, Program, PropertyAccess, PropertyConcreteItem, Return, StaticMethodCall,
    StaticMethodPartialApplication, StaticPropertyAccess, StringPart, Throw, Trait, UnaryPostfix,
    UnaryPrefix, UnaryPrefixOperator, Unset, Variable,
};
use mago_syntax::cst::{
    ArrayAccess, ArrayAppend, Clone as Cloning, ClosureUseClauseVariable, DeclareItem, Extends,
    Foreach, ForeachKeyValueTarget, ForeachTarget, ForeachValueTarget, FunctionLikeParameter,
    Global, MagicConstant, NamedArgument, Namespace, PositionalArgument, Static, TryCatchClause,
    VariadicArrayElement, YieldFrom,
};
use mago_syntax::walker::Walker;
use mago_word::Word;

use crate::eloquent::reads_arguments;
use crate::laravel::array_rule_names;
use crate::laravel::{CALL, VIA, convention_function, convention_member, pipes};
use crate::members::literal_key;
use crate::narrowing::arity;
use crate::syntax::{
    CLASS_CONSTANT, Callback, Slot, argument_value, callable_pair, callback, class_or_string,
    is_this, string_literal,
};
use crate::triggers::{HANDINGS, Moment, RULES, VALIDATING, passes, returns};
use crate::types::Dispatch;

const INVOKE: &str = "__invoke";

#[derive(Debug, Clone)]
pub(crate) enum ClassReference {
    Named(String),
    Own,
    Late,
    Parent(Option<String>),
    UsersParent,
    Expression { span: Span, prefix: Option<String> },
}

impl ClassReference {
    pub(crate) const fn dispatch(&self) -> Dispatch {
        return match self {
            Self::Named(_) | Self::Own | Self::Parent(_) | Self::UsersParent => Dispatch::Exact,
            Self::Late | Self::Expression { .. } => Dispatch::Late,
        };
    }

    pub(crate) fn prefix(&self) -> Option<&str> {
        return match self {
            Self::Expression { prefix, .. } => prefix.as_deref(),
            Self::Named(_) | Self::Own | Self::Late | Self::Parent(_) | Self::UsersParent => None,
        };
    }

    pub(crate) const fn is_relative(&self) -> bool {
        return matches!(
            self,
            Self::Own | Self::Late | Self::Parent(_) | Self::UsersParent
        );
    }

    pub(crate) const fn relative(class: &str) -> Option<Self> {
        if class.eq_ignore_ascii_case("self") {
            return Some(Self::Own);
        }
        if class.eq_ignore_ascii_case("static") {
            return Some(Self::Late);
        }
        if class.eq_ignore_ascii_case("parent") {
            return Some(Self::Parent(None));
        }
        return None;
    }
}

#[derive(Debug, Clone)]
pub(crate) enum Link {
    This,
    Property {
        object: Box<Receiver>,
        member: String,
    },
    Element {
        iterable: Box<Receiver>,
    },
    Offset {
        container: Box<Receiver>,
    },
    Other,
}

#[derive(Debug, Clone)]
pub(crate) struct Receiver {
    pub(crate) span: Span,
    pub(crate) link: Link,
}

impl Receiver {
    pub(crate) fn held_property(&self) -> Option<&str> {
        return match &self.link {
            Link::Property { object, member } if matches!(object.link, Link::This) => {
                Some(member.as_str())
            }
            Link::This
            | Link::Property { .. }
            | Link::Element { .. }
            | Link::Offset { .. }
            | Link::Other => None,
        };
    }

    fn of(object: &Expression<'_>) -> Self {
        let property = |inner: &Expression<'_>, property: &ClassLikeMemberSelector<'_>| {
            return match name(property) {
                Some(Name::Literal(member)) => Link::Property {
                    object: Box::new(Self::of(inner)),
                    member,
                },
                Some(Name::Dynamic(_)) | None => Link::Other,
            };
        };
        let link = match object.unparenthesized() {
            unwrapped if is_this(unwrapped) => Link::This,
            Expression::Access(Access::Property(access)) => {
                property(access.object, &access.property)
            }
            Expression::Access(Access::NullSafeProperty(access)) => {
                property(access.object, &access.property)
            }
            _ => Link::Other,
        };
        return Self {
            span: object.span(),
            link,
        };
    }
}

#[derive(Debug, Clone)]
pub(crate) enum Name {
    Literal(String),
    Dynamic(Span),
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct FirstArgument {
    pub(crate) span: Span,
    pub(crate) literal: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Supplied {
    pub(crate) arity: Option<usize>,
    pub(crate) positional: Vec<Span>,
}

impl Supplied {
    fn of(arguments: Option<&ArgumentList<'_>>) -> Self {
        let positional = arguments
            .into_iter()
            .flat_map(|arguments| return arguments.arguments.iter())
            .map_while(|argument| {
                return match argument {
                    Argument::Positional(positional) if positional.ellipsis.is_none() => {
                        Some(positional.value.span())
                    }
                    Argument::Positional(_) | Argument::Named(_) => None,
                };
            })
            .collect();
        return Self {
            arity: arity(arguments),
            positional,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Calling {
    Object,
    Class,
}

#[derive(Debug, Clone)]
pub(crate) enum Callee {
    Function(Vec<String>),
    Method {
        receiver: Receiver,
        member: Name,
    },
    Static {
        class: ClassReference,
        member: Name,
        calling: Calling,
    },
    New(ClassReference),
}

#[derive(Debug, Clone)]
pub(crate) enum Holder {
    Class(ClassReference),
    Value(Receiver),
}

#[derive(Debug, Clone)]
pub(crate) enum Callable {
    Pair { holder: Holder, method: Name },
    Text(String),
    Value(Receiver),
}

#[derive(Debug, Clone)]
pub(crate) enum Enclosing {
    Method { class: String, name: String },
    Function(String),
    Closure(Word),
}

#[derive(Debug, Clone)]
pub(crate) enum Position {
    Argument {
        callee: Callee,
        slot: Slot,
    },
    Invoked,
    Returned(Enclosing),
    Assigned {
        owner: Holder,
        member: String,
    },
    Defaulted {
        enclosing: Enclosing,
        parameter: String,
    },
}

#[derive(Debug, Clone)]
pub(crate) enum Handed {
    Value(Receiver),
    Declared(Vec<String>),
}

#[derive(Debug, Clone)]
pub(crate) struct Invoked {
    pub(crate) enclosing: Enclosing,
    pub(crate) recipient: Option<Callee>,
}

#[derive(Debug, Clone)]
pub(crate) enum By {
    Code,
    Invocation(Invoked),
}

#[derive(Debug, Clone)]
pub(crate) enum Validating {
    Call { callee: Callee, slot: Slot },
    Returned(Enclosing),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Usage {
    Read,
    Write,
    Update,
    Check,
    Probe,
    Fill,
    Remove,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Iteration {
    Advanced,
    Values,
    Entries,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Conversion {
    Text,
    Json,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Implicit {
    Converted(Conversion),
    Offset(Usage),
    Iterated(Iteration),
    Counted,
    Cloned,
    Serialized,
    Exported,
    Dumped,
}

#[derive(Debug, Clone)]
pub(crate) struct Passage {
    pub(crate) callee: Callee,
    pub(crate) arguments: Vec<Span>,
    pub(crate) arity: Arity,
    pub(crate) within: Option<String>,
    pub(crate) origin: Option<Origin>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Arity {
    Exact,
    AtLeast,
}

#[derive(Debug, Clone)]
pub(crate) enum Origin {
    Argument(Span),
    Class(ClassReference),
}

#[derive(Debug, Clone)]
pub(crate) enum Site {
    Call {
        callee: Callee,
        first_argument: Option<FirstArgument>,
        supplied: Option<Supplied>,
        responded: bool,
    },
    Constant {
        candidates: Vec<String>,
    },
    ClassConstant {
        class: ClassReference,
        member: Name,
    },
    Property {
        receiver: Receiver,
        member: Name,
        usage: Usage,
        key: Option<String>,
    },
    StaticProperty {
        class: ClassReference,
        member: Name,
    },
    Callable {
        position: Position,
        callable: Callable,
    },
    Converted {
        value: Receiver,
        conversion: Conversion,
    },
    Implicit {
        value: Receiver,
        call: Implicit,
    },
    Unserialized {
        options: Option<Receiver>,
    },
    Coerced {
        position: Position,
        value: Receiver,
    },
    Conventional {
        callee: Callee,
        arguments: Vec<(Slot, Receiver)>,
        via: Option<Name>,
    },
    Passed(Passage),
    Handed {
        moment: Moment,
        handed: Handed,
        by: By,
    },
    Rules {
        names: Vec<String>,
        validating: Validating,
    },
    Arguments {
        callee: Callee,
        arguments: Vec<(Slot, Span)>,
    },
    Tested(crate::laravel::testing::Probe),
}

impl Site {
    pub(crate) const fn method_receiver(&self) -> Option<&Receiver> {
        return match self {
            Self::Call {
                callee: Callee::Method { receiver, .. },
                ..
            } => Some(receiver),
            _ => None,
        };
    }

    pub(crate) fn element_key(&self) -> Option<&str> {
        return match self {
            Self::Property { key, .. } => key.as_deref(),
            _ => None,
        };
    }
}

#[derive(Debug, Clone)]
pub(crate) struct Located {
    pub(crate) site: Site,
    pub(crate) offset: u32,
    pub(crate) class: Option<String>,
    pub(crate) in_trait: bool,
}

#[derive(Clone, Default)]
struct Frame {
    class: Option<String>,
    own: Option<String>,
    parent: Option<String>,
    in_trait: bool,
}

#[derive(Clone)]
struct Body {
    enclosing: Enclosing,
    calling: Calling,
    recipient: Option<Callee>,
    returning: usize,
    answering: Option<Span>,
}

impl Body {
    fn responds_to(&self, span: Span) -> bool {
        return self.returning > 0 || self.answering == Some(span);
    }
}

#[derive(Default)]
pub(crate) struct Sites {
    frames: Vec<Frame>,
    bodies: Vec<Body>,
    usages: BTreeMap<(u32, u32), Usage>,
    recipients: BTreeMap<u32, Callee>,
    offsets: BTreeMap<u32, String>,
    strict: bool,
    vias: BTreeMap<(u32, u32), Name>,
    contained: BTreeSet<Word>,
    prefixes: BTreeMap<u32, String>,
    pub(crate) found: Vec<Located>,
}

impl Sites {
    fn frame(&self) -> Frame {
        return self.frames.last().cloned().unwrap_or_default();
    }

    fn calling(&self) -> Calling {
        return self
            .bodies
            .last()
            .map_or(Calling::Class, |body| return body.calling);
    }

    fn usage(&self, span: Span) -> Usage {
        return self
            .usages
            .get(&(span.start.offset, span.end.offset))
            .copied()
            .unwrap_or(Usage::Read);
    }

    fn mark(&mut self, expression: &Expression<'_>, usage: Usage) {
        match expression.unparenthesized() {
            Expression::Array(array) => self.mark_elements(array.elements.iter(), usage),
            Expression::LegacyArray(array) => self.mark_elements(array.elements.iter(), usage),
            Expression::List(list) => self.mark_elements(list.elements.iter(), usage),
            property @ Expression::Access(Access::Property(_) | Access::NullSafeProperty(_)) => {
                let span = property.span();
                self.usages
                    .insert((span.start.offset, span.end.offset), usage);
            }
            Expression::ArrayAccess(access) => self.mark_offset(access.span(), access.array, usage),
            Expression::ArrayAppend(append) => self.mark_offset(append.span(), append.array, usage),
            _ => {}
        }
    }

    fn mark_offset(&mut self, span: Span, container: &Expression<'_>, usage: Usage) {
        self.usages
            .insert((span.start.offset, span.end.offset), usage);
        let probed = matches!(usage, Usage::Check | Usage::Probe | Usage::Fill);
        if probed
            && let inner @ (Expression::ArrayAccess(_) | Expression::ArrayAppend(_)) =
                container.unparenthesized()
        {
            self.mark(inner, Usage::Probe);
        }
    }

    fn mark_elements<'a, 'arena: 'a>(
        &mut self,
        elements: impl Iterator<Item = &'a mago_syntax::cst::ArrayElement<'arena>>,
        usage: Usage,
    ) {
        for element in elements {
            match element {
                mago_syntax::cst::ArrayElement::KeyValue(pair) => self.mark(pair.value, usage),
                mago_syntax::cst::ArrayElement::Value(value) => self.mark(value.value, usage),
                mago_syntax::cst::ArrayElement::Variadic(_)
                | mago_syntax::cst::ArrayElement::Missing(_) => {}
            }
        }
    }
}

pub(crate) struct Collector<'n, 'arena> {
    pub(crate) names: &'n ResolvedNames<'arena>,
    pub(crate) codebase: &'n CodebaseMetadata,
    pub(crate) file: &'n File,
}

const ROUTE_VIEW: &str = "view";

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn variable_name(name: &[u8]) -> String {
    return text(name).trim_start_matches('$').to_owned();
}

pub(crate) fn name(selector: &ClassLikeMemberSelector<'_>) -> Option<Name> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => {
            Some(Name::Literal(text(identifier.value)))
        }
        ClassLikeMemberSelector::Variable(variable) => Some(Name::Dynamic(variable.span())),
        ClassLikeMemberSelector::Expression(expression) => {
            Some(string_literal(expression.expression).map_or_else(
                || return Name::Dynamic(expression.expression.span()),
                Name::Literal,
            ))
        }
        ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn constant_name(selector: &ClassLikeConstantSelector<'_>) -> Option<Name> {
    return match selector {
        ClassLikeConstantSelector::Identifier(identifier) => {
            Some(Name::Literal(text(identifier.value)))
        }
        ClassLikeConstantSelector::Expression(expression) => {
            Some(string_literal(expression.expression).map_or_else(
                || return Name::Dynamic(expression.expression.span()),
                Name::Literal,
            ))
        }
        ClassLikeConstantSelector::Missing(_) => None,
    };
}

fn method_name(expression: &Expression<'_>) -> Name {
    return string_literal(expression)
        .map_or_else(|| return Name::Dynamic(expression.span()), Name::Literal);
}

fn names_method_by_argument(
    selector: &ClassLikeMemberSelector<'_>,
    arguments: &ArgumentList<'_>,
) -> bool {
    let Some(Name::Literal(member)) = name(selector) else {
        return false;
    };
    let named = if member.eq_ignore_ascii_case(VIA) {
        argument_for(arguments, 0, "method")
    } else if member.eq_ignore_ascii_case(CALL) {
        argument_for(arguments, 2, "defaultmethod")
    } else {
        None
    };
    return named.is_some_and(|value| return string_literal(value.unparenthesized()).is_none());
}

enum Naming<'a, 'arena> {
    Object(&'a Expression<'arena>),
    Class(&'a Expression<'arena>),
    Pair(&'a Expression<'arena>),
    Unbounded,
}

fn naming<'a, 'arena>(expression: &'a Expression<'arena>) -> Option<Naming<'a, 'arena>> {
    let selected = |selector: &ClassLikeMemberSelector<'_>| {
        return matches!(name(selector), Some(Name::Dynamic(_)));
    };
    let called = |object: &'a Expression<'arena>,
                  method: &ClassLikeMemberSelector<'_>,
                  arguments: &ArgumentList<'_>,
                  on: fn(&'a Expression<'arena>) -> Naming<'a, 'arena>| {
        if names_method_by_argument(method, arguments) {
            return Some(Naming::Unbounded);
        }
        return selected(method).then(|| return on(object));
    };
    return match expression {
        Expression::Call(mago_syntax::cst::Call::Method(call)) => called(
            call.object,
            &call.method,
            &call.argument_list,
            Naming::Object,
        ),
        Expression::Call(mago_syntax::cst::Call::NullSafeMethod(call)) => called(
            call.object,
            &call.method,
            &call.argument_list,
            Naming::Object,
        ),
        Expression::Call(mago_syntax::cst::Call::StaticMethod(call)) => {
            called(call.class, &call.method, &call.argument_list, Naming::Class)
        }
        Expression::PartialApplication(mago_syntax::cst::PartialApplication::Method(call)) => {
            selected(&call.method).then(|| return Naming::Object(call.object))
        }
        Expression::PartialApplication(mago_syntax::cst::PartialApplication::StaticMethod(
            call,
        )) => selected(&call.method).then(|| return Naming::Class(call.class)),
        Expression::Access(Access::Property(access)) => {
            selected(&access.property).then(|| return Naming::Object(access.object))
        }
        Expression::Access(Access::NullSafeProperty(access)) => {
            selected(&access.property).then(|| return Naming::Object(access.object))
        }
        Expression::Access(Access::ClassConstant(access)) => {
            matches!(constant_name(&access.constant), Some(Name::Dynamic(_)))
                .then(|| return Naming::Class(access.class))
        }
        Expression::Access(Access::StaticProperty(access)) => {
            (!matches!(access.property, Variable::Direct(_)))
                .then(|| return Naming::Class(access.class))
        }
        other => callable_pair(other)
            .filter(|(_, method)| return matches!(method_name(method), Name::Dynamic(_)))
            .map(|(holder, _)| return Naming::Pair(holder)),
    };
}

const fn may_hold_object(expression: &Expression<'_>) -> bool {
    return !matches!(
        expression,
        Expression::Literal(_)
            | Expression::CompositeString(_)
            | Expression::MagicConstant(_)
            | Expression::Binary(Binary {
                operator: BinaryOperator::StringConcat(_),
                ..
            })
    );
}

const fn may_be_object(expression: &Expression<'_>) -> bool {
    return may_hold_object(expression)
        && !matches!(
            expression,
            Expression::Array(_)
                | Expression::LegacyArray(_)
                | Expression::List(_)
                | Expression::Closure(_)
                | Expression::ArrowFunction(_)
        );
}

impl Implicit {
    const fn admits(self, expression: &Expression<'_>) -> bool {
        return match self {
            Self::Converted(Conversion::Json)
            | Self::Serialized
            | Self::Exported
            | Self::Dumped => may_hold_object(expression),
            Self::Converted(Conversion::Text)
            | Self::Offset(_)
            | Self::Iterated(_)
            | Self::Counted
            | Self::Cloned => may_be_object(expression),
        };
    }

    const fn keywords(self) -> &'static [&'static str] {
        return match self {
            Self::Offset(_) => &["[", "list"],
            Self::Iterated(_) => &["foreach", "yield", "...", ITERATOR_TO_ARRAY],
            Self::Cloned => &["clone"],
            Self::Converted(_)
            | Self::Counted
            | Self::Serialized
            | Self::Exported
            | Self::Dumped => &[],
        };
    }

    pub(crate) fn words(self) -> Vec<&'static str> {
        let kind = std::mem::discriminant(&self);
        return FIRST_ARGUMENT
            .iter()
            .map(|(function, _, call)| return (*function, *call))
            .chain(EVERY_ARGUMENT.iter().copied())
            .filter(|(_, call)| return std::mem::discriminant(call) == kind)
            .map(|(function, _)| return function)
            .chain(self.keywords().iter().copied())
            .collect();
    }
}

const FIRST_ARGUMENT: [(&str, &str, Implicit); 9] = [
    (
        "json_encode",
        "value",
        Implicit::Converted(Conversion::Json),
    ),
    ("strval", "value", Implicit::Converted(Conversion::Text)),
    ("count", "value", Implicit::Counted),
    ("sizeof", "value", Implicit::Counted),
    (
        "iterator_count",
        "iterator",
        Implicit::Iterated(Iteration::Advanced),
    ),
    (
        "iterator_apply",
        "iterator",
        Implicit::Iterated(Iteration::Advanced),
    ),
    ("serialize", "value", Implicit::Serialized),
    ("var_export", "value", Implicit::Exported),
    ("print_r", "value", Implicit::Dumped),
];
const EVERY_ARGUMENT: [(&str, Implicit); 4] = [
    ("var_dump", Implicit::Dumped),
    ("debug_zval_dump", Implicit::Dumped),
    ("dump", Implicit::Dumped),
    ("dd", Implicit::Dumped),
];
const ITERATOR_TO_ARRAY: &str = "iterator_to_array";
pub(crate) const UNSERIALIZE: &str = "unserialize";
const STRICT_TYPES: &[u8] = b"strict_types";

fn argument_for<'a, 'arena>(
    arguments: &'a ArgumentList<'arena>,
    position: usize,
    parameter: &str,
) -> Option<&'a Expression<'arena>> {
    return arguments
        .arguments
        .iter()
        .enumerate()
        .find(|(index, argument)| {
            return Slot::of(*index, argument).binds(position, parameter, false);
        })
        .map(|(_, argument)| return argument_value(argument));
}

const fn is_spread(argument: &Argument<'_>) -> bool {
    return matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some());
}

impl Collector<'_, '_> {
    fn resolved(&self, identifier: &Identifier<'_>) -> String {
        return text(self.names.get(identifier));
    }

    fn first_argument(&self, value: Option<&Expression<'_>>) -> Option<FirstArgument> {
        let value = value?;
        return Some(FirstArgument {
            span: value.span(),
            literal: class_or_string(self.names, value),
        });
    }

    fn class_reference(&self, expression: &Expression<'_>, sites: &Sites) -> ClassReference {
        return match expression {
            Expression::Identifier(identifier) => ClassReference::Named(self.resolved(identifier)),
            Expression::Self_(_) => ClassReference::Own,
            Expression::Static(_) => ClassReference::Late,
            Expression::Parent(_) => Self::parent_reference(sites),
            other => ClassReference::Expression {
                span: other.span(),
                prefix: sites.prefixes.get(&other.span().start.offset).cloned(),
            },
        };
    }

    fn parent_reference(sites: &Sites) -> ClassReference {
        let frame = sites.frame();
        if frame.in_trait {
            return ClassReference::UsersParent;
        }
        return ClassReference::Parent(frame.parent);
    }

    fn named_reference(class: &str, sites: &Sites) -> ClassReference {
        return match ClassReference::relative(class) {
            Some(ClassReference::Parent(_)) => Self::parent_reference(sites),
            Some(relative) => relative,
            None => ClassReference::Named(class.trim_start_matches('\\').to_owned()),
        };
    }

    fn text_callable(text: String, sites: &Sites) -> Callable {
        if let Callback::Static { class, method } = callback(&text)
            && ClassReference::relative(class).is_some()
        {
            return Callable::Pair {
                holder: Holder::Class(Self::named_reference(class, sites)),
                method: Name::Literal(method.to_owned()),
            };
        }
        return Callable::Text(text);
    }

    fn candidates(&self, identifier: &Identifier<'_>) -> Vec<String> {
        let mut candidates = vec![self.resolved(identifier)];
        if let Identifier::Local(local) = identifier {
            candidates.push(text(local.value));
        }
        return candidates;
    }

    fn original(&self, class: &str) -> String {
        return self.codebase.get_class_like(class.as_bytes()).map_or_else(
            || return class.to_owned(),
            |metadata| return metadata.original_name.to_string(),
        );
    }

    fn enter(&self, name: &LocalIdentifier<'_>, sites: &mut Sites, in_trait: bool) {
        let resolved = text(self.names.resolve(name).unwrap_or(name.value));
        let parent = self
            .codebase
            .get_class_like(resolved.as_bytes())
            .and_then(|metadata| return metadata.direct_parent_class)
            .map(|parent| return self.original(&parent.to_string()));
        let class = self.original(&resolved);
        sites.frames.push(Frame {
            class: Some(class.clone()),
            own: Some(class),
            parent,
            in_trait,
        });
    }

    fn push(sites: &mut Sites, site: Site, span: Span) {
        let frame = sites.frame();
        sites.found.push(Located {
            site,
            offset: span.start.offset,
            class: frame.class,
            in_trait: frame.in_trait,
        });
    }

    fn holder(&self, expression: &Expression<'_>, sites: &Sites) -> Holder {
        if let Expression::Access(Access::ClassConstant(access)) = expression.unparenthesized()
            && let ClassLikeConstantSelector::Identifier(constant) = &access.constant
            && constant.value.eq_ignore_ascii_case(CLASS_CONSTANT)
        {
            return Holder::Class(self.class_reference(access.class, sites));
        }
        if let Some(class) = string_literal(expression.unparenthesized()) {
            return Holder::Class(Self::named_reference(&class, sites));
        }
        return Holder::Value(Receiver::of(expression));
    }

    fn callable(&self, expression: &Expression<'_>, sites: &Sites) -> Option<Callable> {
        if let Some((holder, method)) = callable_pair(expression) {
            return Some(Callable::Pair {
                holder: self.holder(holder, sites),
                method: method_name(method),
            });
        }
        return match expression.unparenthesized() {
            Expression::Literal(Literal::String(_)) => string_literal(expression.unparenthesized())
                .map(|text| return Self::text_callable(text, sites)),
            Expression::Literal(_)
            | Expression::Array(_)
            | Expression::LegacyArray(_)
            | Expression::Closure(_)
            | Expression::ArrowFunction(_)
            | Expression::PartialApplication(_) => None,
            _ => Some(Callable::Value(Receiver::of(expression))),
        };
    }

    fn place(&self, expression: &Expression<'_>, position: Position, sites: &mut Sites) {
        if let Some(callable) = self.callable(expression, sites) {
            Self::push(
                sites,
                Site::Callable { position, callable },
                expression.span(),
            );
        }
    }

    fn arguments(&self, callee: &Callee, arguments: &ArgumentList<'_>, sites: &mut Sites) {
        for (position, argument) in arguments.arguments.iter().enumerate() {
            let position_of = Position::Argument {
                callee: callee.clone(),
                slot: Slot::of(position, argument),
            };
            Self::hand_to(argument_value(argument), callee, sites);
            Self::rules(
                argument_value(argument),
                callee,
                Slot::of(position, argument),
                sites,
            );
            if is_spread(argument) {
                Self::implicit(
                    argument_value(argument),
                    Implicit::Iterated(Iteration::Entries),
                    sites,
                );
            } else {
                Self::coerce(argument_value(argument), &position_of, sites);
            }
            self.place(argument_value(argument), position_of, sites);
        }
    }

    fn coerce(value: &Expression<'_>, position: &Position, sites: &mut Sites) {
        let value = value.unparenthesized();
        if sites.strict || !may_be_object(value) {
            return;
        }
        let site = Site::Coerced {
            position: position.clone(),
            value: Receiver::of(value),
        };
        Self::push(sites, site, value.span());
    }

    fn conventional(
        &self,
        callee: &Callee,
        arguments: &ArgumentList<'_>,
        via: Option<Name>,
        span: Span,
        sites: &mut Sites,
    ) {
        let named = match callee {
            Callee::Method {
                member: Name::Literal(member),
                ..
            }
            | Callee::Static {
                member: Name::Literal(member),
                ..
            } => convention_member(member),
            Callee::New(_) => !arguments.arguments.is_empty(),
            Callee::Function(candidates) => self
                .declared_function(candidates)
                .is_some_and(|function| return convention_function(function)),
            Callee::Method { .. } | Callee::Static { .. } => false,
        };
        if !named {
            return;
        }
        let arguments = arguments
            .arguments
            .iter()
            .enumerate()
            .map(|(position, argument)| {
                return (
                    Slot::of(position, argument),
                    Receiver::of(argument_value(argument)),
                );
            })
            .collect();
        let site = Site::Conventional {
            callee: callee.clone(),
            arguments,
            via,
        };
        Self::push(sites, site, span);
    }

    fn chain_calls<'a, 'arena>(
        object: &'a Expression<'arena>,
    ) -> impl Iterator<
        Item = (
            Span,
            &'a ClassLikeMemberSelector<'arena>,
            &'a ArgumentList<'arena>,
        ),
    > {
        let mut current = Some(object.unparenthesized());
        return std::iter::from_fn(move || {
            let (next, method, arguments) = match current? {
                Expression::Call(mago_syntax::cst::Call::Method(call)) => {
                    (call.object, &call.method, &call.argument_list)
                }
                Expression::Call(mago_syntax::cst::Call::NullSafeMethod(call)) => {
                    (call.object, &call.method, &call.argument_list)
                }
                _ => return None,
            };
            let span = current?.span();
            current = Some(next.unparenthesized());
            return Some((span, method, arguments));
        });
    }

    fn via_of(arguments: &ArgumentList<'_>) -> Option<Name> {
        return argument_for(arguments, 0, "method").map(method_name);
    }

    fn is_via(method: &ClassLikeMemberSelector<'_>) -> bool {
        return matches!(name(method), Some(Name::Literal(member)) if member.eq_ignore_ascii_case(VIA));
    }

    fn piped_via(
        callee: &Callee,
        object: &Expression<'_>,
        span: Span,
        sites: &Sites,
    ) -> Option<Name> {
        let Callee::Method {
            member: Name::Literal(member),
            ..
        } = callee
        else {
            return None;
        };
        if !pipes(member) {
            return None;
        }
        if let Some(via) = sites.vias.get(&(span.start.offset, span.end.offset)) {
            return Some(via.clone());
        }
        return Self::chain_calls(object)
            .find(|(_, method, _)| return Self::is_via(method))
            .and_then(|(_, _, arguments)| return Self::via_of(arguments));
    }

    fn mark_via(
        method: &ClassLikeMemberSelector<'_>,
        object: &Expression<'_>,
        arguments: &ArgumentList<'_>,
        sites: &mut Sites,
    ) {
        if !Self::is_via(method) {
            return;
        }
        let Some(via) = Self::via_of(arguments) else {
            return;
        };
        for (span, _, _) in Self::chain_calls(object) {
            sites
                .vias
                .insert((span.start.offset, span.end.offset), via.clone());
        }
    }

    fn hand_to(value: &Expression<'_>, callee: &Callee, sites: &mut Sites) {
        if let function @ (Expression::Closure(_) | Expression::ArrowFunction(_)) =
            value.unparenthesized()
        {
            sites
                .recipients
                .insert(function.span().start.offset, callee.clone());
        }
    }

    fn invoked(sites: &Sites) -> Option<Invoked> {
        return sites.bodies.last().map(|body| {
            return Invoked {
                enclosing: body.enclosing.clone(),
                recipient: body.recipient.clone(),
            };
        });
    }

    fn rules(value: &Expression<'_>, callee: &Callee, slot: Slot, sites: &mut Sites) {
        let validates = |name: &str| {
            return VALIDATING
                .iter()
                .any(|wanted| return wanted.eq_ignore_ascii_case(name));
        };
        let named = match callee {
            Callee::Function(candidates) => candidates.iter().any(|candidate| {
                return validates(candidate.rsplit('\\').next().unwrap_or(candidate));
            }),
            Callee::Method {
                member: Name::Literal(member),
                ..
            }
            | Callee::Static {
                member: Name::Literal(member),
                ..
            } => validates(member),
            Callee::Method { .. } | Callee::Static { .. } | Callee::New(_) => false,
        };
        if !named
            || !matches!(
                value.unparenthesized(),
                Expression::Array(_) | Expression::LegacyArray(_)
            )
        {
            return;
        }
        let validating = Validating::Call {
            callee: callee.clone(),
            slot,
        };
        Self::push_rules(value, validating, sites);
    }

    fn push_rules(value: &Expression<'_>, validating: Validating, sites: &mut Sites) {
        let mut names = Vec::new();
        array_rule_names(value, &mut names);
        if names.is_empty() {
            return;
        }
        names.sort();
        names.dedup();
        Self::push(sites, Site::Rules { names, validating }, value.span());
    }

    fn hand(sites: &mut Sites, moment: Moment, value: &Expression<'_>, by: By) {
        let site = Site::Handed {
            moment,
            handed: Handed::Value(Receiver::of(value)),
            by,
        };
        Self::push(sites, site, value.span());
    }

    fn parameters(&self, parameters: &FunctionLikeParameterList<'_>, sites: &mut Sites) {
        let Some(invoked) = Self::invoked(sites) else {
            return;
        };
        for parameter in &parameters.parameters {
            let mut declared = Vec::new();
            if let Some(hint) = &parameter.hint {
                crate::syntax::hint_classes(self.names, hint, None, &mut declared);
            }
            if declared.is_empty() {
                continue;
            }
            let site = Site::Handed {
                moment: Moment::Resolved,
                handed: Handed::Declared(declared),
                by: By::Invocation(invoked.clone()),
            };
            Self::push(sites, site, parameter.span());
        }
    }

    fn handed_arguments(
        &self,
        candidates: &[String],
        arguments: &ArgumentList<'_>,
        sites: &mut Sites,
    ) {
        for handing in &HANDINGS {
            if !self.function_named(candidates, handing.function) {
                continue;
            }
            let handed = arguments
                .arguments
                .iter()
                .enumerate()
                .find(|(position, argument)| {
                    return Slot::of(*position, argument).binds(
                        handing.position,
                        handing.parameter,
                        false,
                    );
                })
                .map(|(_, argument)| return argument_value(argument));
            if let Some(value) = handed {
                Self::hand(sites, handing.moment, value, By::Code);
            }
        }
    }

    fn partial_arguments(
        &self,
        callee: &Callee,
        arguments: &PartialArgumentList<'_>,
        sites: &mut Sites,
    ) {
        for (position, argument) in arguments.arguments.iter().enumerate() {
            let (value, slot) = match argument {
                PartialArgument::Positional(positional) => {
                    (positional.value, Slot::Position(position))
                }
                PartialArgument::Named(named) => (
                    named.value,
                    Slot::Named(crate::syntax::parameter_name(named.name.value)),
                ),
                PartialArgument::NamedPlaceholder(_)
                | PartialArgument::Placeholder(_)
                | PartialArgument::VariadicPlaceholder(_) => continue,
            };
            let position_of = Position::Argument {
                callee: callee.clone(),
                slot,
            };
            self.place(value, position_of, sites);
        }
    }

    fn first_partial<'a, 'arena>(
        arguments: &'a PartialArgumentList<'arena>,
    ) -> Option<&'a Expression<'arena>> {
        return match arguments.arguments.first()? {
            PartialArgument::Positional(positional) => Some(positional.value),
            PartialArgument::Named(named) => Some(named.value),
            PartialArgument::NamedPlaceholder(_)
            | PartialArgument::Placeholder(_)
            | PartialArgument::VariadicPlaceholder(_) => None,
        };
    }

    fn call(&self, callee: Callee, first: Option<&Expression<'_>>, span: Span, sites: &mut Sites) {
        let site = Site::Call {
            callee,
            first_argument: self.first_argument(first),
            supplied: None,
            responded: Self::responded(sites, span),
        };
        Self::push(sites, site, span);
    }

    fn within(sites: &Sites) -> Option<String> {
        return match sites.bodies.last().map(|body| return &body.enclosing) {
            Some(Enclosing::Method { name, .. }) => Some(name.clone()),
            Some(Enclosing::Function(_) | Enclosing::Closure(_)) | None => None,
        };
    }

    fn origin(&self, object: &Expression<'_>, sites: &Sites) -> Option<Origin> {
        return match object.unparenthesized() {
            Expression::Call(mago_syntax::cst::Call::Function(call)) => {
                match call.argument_list.arguments.first() {
                    Some(Argument::Positional(positional)) if positional.ellipsis.is_none() => {
                        Some(Origin::Argument(positional.value.span()))
                    }
                    Some(Argument::Positional(_) | Argument::Named(_)) | None => None,
                }
            }
            Expression::Call(mago_syntax::cst::Call::StaticMethod(call)) => {
                Some(Origin::Class(self.class_reference(call.class, sites)))
            }
            _ => None,
        };
    }

    fn passed(
        &self,
        callee: &Callee,
        arguments: &ArgumentList<'_>,
        object: Option<&Expression<'_>>,
        span: Span,
        sites: &mut Sites,
    ) {
        let name = match callee {
            Callee::Method {
                member: Name::Literal(member),
                ..
            }
            | Callee::Static {
                member: Name::Literal(member),
                ..
            }
            | Callee::New(ClassReference::Named(member)) => member,
            Callee::Method { .. }
            | Callee::Static { .. }
            | Callee::New(_)
            | Callee::Function(_) => {
                return;
            }
        };
        if !passes(name) {
            return;
        }
        let listed = arguments.arguments.len();
        let arguments: Vec<Span> = arguments
            .arguments
            .iter()
            .map_while(|argument| {
                return match argument {
                    Argument::Positional(positional) if positional.ellipsis.is_none() => {
                        Some(positional.value.span())
                    }
                    Argument::Positional(_) | Argument::Named(_) => None,
                };
            })
            .collect();
        let arity = if arguments.len() == listed {
            Arity::Exact
        } else {
            Arity::AtLeast
        };
        let site = Site::Passed(Passage {
            callee: callee.clone(),
            arguments,
            arity,
            within: Self::within(sites),
            origin: object.and_then(|object| return self.origin(object, sites)),
        });
        Self::push(sites, site, span);
    }

    fn returned(value: &Expression<'_>, sites: &mut Sites) {
        let Some(Body {
            enclosing: Enclosing::Method { name, .. },
            calling: Calling::Class,
            ..
        }) = sites.bodies.last()
        else {
            return;
        };
        if !returns(name) {
            return;
        }
        let name = name.clone();
        let site = Site::Passed(Passage {
            callee: Callee::Static {
                class: ClassReference::Own,
                member: Name::Literal(name.clone()),
                calling: Calling::Class,
            },
            arguments: vec![value.span()],
            arity: Arity::Exact,
            within: Some(name),
            origin: None,
        });
        Self::push(sites, site, value.span());
    }

    fn named_by_arguments(
        callee: &Callee,
        arguments: &ArgumentList<'_>,
        span: Span,
        sites: &mut Sites,
    ) {
        let reads = match callee {
            Callee::Method {
                member: Name::Literal(member),
                ..
            }
            | Callee::Static {
                member: Name::Literal(member),
                ..
            } => reads_arguments(member) || member.eq_ignore_ascii_case(ROUTE_VIEW),
            Callee::New(_) => true,
            Callee::Function(_) | Callee::Method { .. } | Callee::Static { .. } => false,
        };
        if !reads {
            return;
        }
        let arguments = arguments
            .arguments
            .iter()
            .enumerate()
            .map(|(position, argument)| {
                return (
                    Slot::of(position, argument),
                    argument_value(argument).span(),
                );
            })
            .collect();
        let site = Site::Arguments {
            callee: callee.clone(),
            arguments,
        };
        Self::push(sites, site, span);
    }

    fn method_callee(
        object: &Expression<'_>,
        method: &ClassLikeMemberSelector<'_>,
    ) -> Option<Callee> {
        return Some(Callee::Method {
            receiver: Receiver::of(object),
            member: name(method)?,
        });
    }

    fn static_callee(
        &self,
        class: &Expression<'_>,
        method: &ClassLikeMemberSelector<'_>,
        sites: &Sites,
    ) -> Option<Callee> {
        return Some(Callee::Static {
            class: self.class_reference(class, sites),
            member: name(method)?,
            calling: sites.calling(),
        });
    }

    fn implicit(expression: &Expression<'_>, call: Implicit, sites: &mut Sites) {
        let value = expression.unparenthesized();
        if !call.admits(value) {
            return;
        }
        let site = match call {
            Implicit::Converted(conversion) => Site::Converted {
                value: Receiver::of(value),
                conversion,
            },
            other => Site::Implicit {
                value: Receiver::of(value),
                call: other,
            },
        };
        Self::push(sites, site, value.span());
    }

    fn destructured(pattern: &Expression<'_>, value: Receiver, sites: &mut Sites) {
        let elements = match pattern.unparenthesized() {
            Expression::Array(array) => array.elements.as_slice(),
            Expression::LegacyArray(array) => array.elements.as_slice(),
            Expression::List(list) => list.elements.as_slice(),
            _ => return,
        };
        for element in elements {
            let nested = match element {
                mago_syntax::cst::ArrayElement::KeyValue(pair) => pair.value,
                mago_syntax::cst::ArrayElement::Value(value) => value.value,
                mago_syntax::cst::ArrayElement::Variadic(_)
                | mago_syntax::cst::ArrayElement::Missing(_) => continue,
            };
            let offset = Receiver {
                span: nested.span(),
                link: Link::Offset {
                    container: Box::new(value.clone()),
                },
            };
            Self::destructured(nested, offset, sites);
        }
        let span = pattern.span();
        let site = Site::Implicit {
            value,
            call: Implicit::Offset(Usage::Read),
        };
        Self::push(sites, site, span);
    }

    fn convert(expression: &Expression<'_>, conversion: Conversion, sites: &mut Sites) {
        Self::implicit(expression, Implicit::Converted(conversion), sites);
    }

    fn declared_function<'c>(&self, candidates: &'c [String]) -> Option<&'c String> {
        return candidates
            .iter()
            .find(|candidate| return self.codebase.get_function(candidate.as_bytes()).is_some());
    }

    fn function_named(&self, candidates: &[String], wanted: &str) -> bool {
        return self
            .declared_function(candidates)
            .is_some_and(|found| return found.eq_ignore_ascii_case(wanted));
    }

    fn implicit_call(
        &self,
        candidates: &[String],
        arguments: &ArgumentList<'_>,
        span: Span,
        sites: &mut Sites,
    ) {
        let Some(function) = self.declared_function(candidates) else {
            return;
        };
        let named = |name: &str| return function.eq_ignore_ascii_case(name);
        if let Some((_, call)) = EVERY_ARGUMENT.iter().find(|(name, _)| return named(name)) {
            for argument in &arguments.arguments {
                Self::implicit(argument_value(argument), *call, sites);
            }
            return;
        }
        if named(UNSERIALIZE) {
            let options = argument_for(arguments, 1, "options").map(Receiver::of);
            Self::push(sites, Site::Unserialized { options }, span);
            return;
        }
        if named(ITERATOR_TO_ARRAY) {
            let iteration = match argument_for(arguments, 1, "preserve_keys")
                .map(Expression::unparenthesized)
            {
                Some(Expression::Literal(Literal::False(_))) => Iteration::Values,
                _ => Iteration::Entries,
            };
            if let Some(value) = argument_for(arguments, 0, "iterator") {
                Self::implicit(value, Implicit::Iterated(iteration), sites);
            }
            return;
        }
        let Some((_, parameter, call)) = FIRST_ARGUMENT
            .iter()
            .find(|(name, _, _)| return named(name))
        else {
            return;
        };
        if let Some(value) = argument_for(arguments, 0, parameter) {
            Self::implicit(value, *call, sites);
        }
    }

    fn open(sites: &mut Sites, enclosing: Enclosing, calling: Calling, span: Span) {
        let recipient = sites.recipients.remove(&span.start.offset);
        sites.bodies.push(Body {
            enclosing,
            calling,
            recipient,
            returning: 0,
            answering: None,
        });
    }

    fn responded(sites: &Sites, span: Span) -> bool {
        return sites.bodies.last().is_some_and(|body| {
            return body.responds_to(span);
        });
    }

    fn entered_return(sites: &mut Sites) {
        if let Some(body) = sites.bodies.last_mut() {
            body.returning = body.returning.saturating_add(1);
        }
    }

    fn left_return(sites: &mut Sites) {
        if let Some(body) = sites.bodies.last_mut() {
            body.returning = body.returning.saturating_sub(1);
        }
    }

    fn answering(sites: &mut Sites, expression: &Expression<'_>) {
        if let Some(body) = sites.bodies.last_mut() {
            body.answering = Some(expression.unparenthesized().span());
        }
    }

    fn closure_name(&self, span: Span) -> Word {
        return build_synthetic_name("closure", self.file, span);
    }

    fn element_key(access: &ArrayAccess<'_>, sites: &mut Sites) {
        let receiver = access.array.unparenthesized();
        if !matches!(
            receiver,
            Expression::Access(Access::Property(_) | Access::NullSafeProperty(_))
        ) {
            return;
        }
        let Some(key) = literal_key(access.index) else {
            return;
        };
        sites.offsets.insert(receiver.span().start.offset, key);
    }

    fn property(
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        span: Span,
        sites: &mut Sites,
    ) {
        if let Some(member) = name(selector) {
            let site = Site::Property {
                receiver: Receiver::of(object),
                member,
                usage: sites.usage(span),
                key: sites.offsets.remove(&span.start.offset),
            };
            Self::push(sites, site, span);
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Sites> for Collector<'_, 'arena> {
    fn walk_in_program(&self, program: &'ast Program<'arena>, sites: &mut Sites) {
        sites.contained = contained::contained(self.file, program);
        sites.prefixes = class_prefixes(self.names, program);
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, sites: &mut Sites) {
        self.enter(&class.name, sites, false);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, sites: &mut Sites) {
        sites.frames.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, sites: &mut Sites) {
        self.enter(&enumeration.name, sites, false);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, sites: &mut Sites) {
        sites.frames.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, sites: &mut Sites) {
        self.enter(&used.name, sites, true);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, sites: &mut Sites) {
        sites.frames.pop();
    }

    fn walk_in_anonymous_class(&self, class: &'ast AnonymousClass<'arena>, sites: &mut Sites) {
        let parent = class
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map(|identifier| return self.resolved(identifier));
        sites.frames.push(Frame {
            class: parent.clone(),
            own: Some(get_anonymous_class_name(self.file, class.span()).to_string()),
            parent,
            in_trait: false,
        });
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, sites: &mut Sites) {
        sites.frames.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, sites: &mut Sites) {
        let Some(class) = sites.frame().own else {
            return;
        };
        let calling = if method.modifiers.contains_static() {
            Calling::Class
        } else {
            Calling::Object
        };
        let enclosing = Enclosing::Method {
            class,
            name: text(method.name.value),
        };
        Self::open(sites, enclosing, calling, method.span());
        if let MethodBody::Concrete(_) = method.body {
            self.parameters(&method.parameter_list, sites);
        }
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, sites: &mut Sites) {
        sites.bodies.pop();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, sites: &mut Sites) {
        let resolved = text(
            self.names
                .resolve(&function.name)
                .unwrap_or(function.name.value),
        );
        Self::open(
            sites,
            Enclosing::Function(resolved),
            Calling::Class,
            function.span(),
        );
        self.parameters(&function.parameter_list, sites);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, sites: &mut Sites) {
        sites.bodies.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, sites: &mut Sites) {
        let calling = if closure.r#static.is_some() {
            Calling::Class
        } else {
            sites.calling()
        };
        Self::open(
            sites,
            Enclosing::Closure(self.closure_name(closure.span())),
            calling,
            closure.span(),
        );
        self.parameters(&closure.parameter_list, sites);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, sites: &mut Sites) {
        sites.bodies.pop();
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, sites: &mut Sites) {
        let calling = if arrow.r#static.is_some() {
            Calling::Class
        } else {
            sites.calling()
        };
        let name = self.closure_name(arrow.span());
        let enclosing = Enclosing::Closure(name);
        let returned = Position::Returned(enclosing.clone());
        Self::coerce(arrow.expression, &returned, sites);
        if !sites.contained.contains(&name) {
            self.place(arrow.expression, returned, sites);
        }
        Self::open(sites, enclosing, calling, arrow.span());
        Self::answering(sites, arrow.expression);
        self.parameters(&arrow.parameter_list, sites);
        if let Some(invoked) = Self::invoked(sites) {
            Self::hand(
                sites,
                Moment::Responded,
                arrow.expression,
                By::Invocation(invoked),
            );
        }
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, sites: &mut Sites) {
        sites.bodies.pop();
    }

    fn walk_out_return(&self, _: &'ast Return<'arena>, sites: &mut Sites) {
        Self::left_return(sites);
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, sites: &mut Sites) {
        Self::entered_return(sites);
        let (Some(value), Some(body)) = (statement.value, sites.bodies.last()) else {
            return;
        };
        let position = Position::Returned(body.enclosing.clone());
        let contained =
            matches!(&body.enclosing, Enclosing::Closure(name) if sites.contained.contains(name));
        Self::returned(value, sites);
        Self::coerce(value, &position, sites);
        if !contained {
            self.place(value, position, sites);
        }
        if let Some(invoked) = Self::invoked(sites) {
            if let Enclosing::Method { name, .. } = &invoked.enclosing
                && name.eq_ignore_ascii_case(RULES)
                && matches!(
                    value.unparenthesized(),
                    Expression::Array(_) | Expression::LegacyArray(_)
                )
            {
                Self::push_rules(
                    value,
                    Validating::Returned(invoked.enclosing.clone()),
                    sites,
                );
            }
            Self::hand(sites, Moment::Responded, value, By::Invocation(invoked));
        }
    }

    fn walk_in_throw(&self, thrown: &'ast Throw<'arena>, sites: &mut Sites) {
        Self::hand(sites, Moment::Thrown, thrown.exception, By::Code);
    }

    fn walk_in_property_concrete_item(
        &self,
        item: &'ast PropertyConcreteItem<'arena>,
        sites: &mut Sites,
    ) {
        let position = Position::Assigned {
            owner: Holder::Class(ClassReference::Own),
            member: variable_name(item.variable.name),
        };
        self.place(item.value, position, sites);
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, sites: &mut Sites) {
        let usage = match assignment.operator {
            AssignmentOperator::Assign(_) => Usage::Write,
            AssignmentOperator::Coalesce(_) => Usage::Fill,
            _ => Usage::Update,
        };
        sites.mark(assignment.lhs, usage);
        if let AssignmentOperator::Concat(_) = assignment.operator {
            Self::convert(assignment.lhs, Conversion::Text, sites);
            Self::convert(assignment.rhs, Conversion::Text, sites);
        }
        let owner = match assignment.lhs.unparenthesized() {
            Expression::Access(Access::Property(access)) => name(&access.property)
                .map(|member| return (Holder::Value(Receiver::of(access.object)), member)),
            Expression::Access(Access::StaticProperty(access)) => match &access.property {
                Variable::Direct(direct) => Some((
                    Holder::Class(self.class_reference(access.class, sites)),
                    Name::Literal(variable_name(direct.name)),
                )),
                Variable::Indirect(_) | Variable::Nested(_) => None,
            },
            _ => None,
        };
        if let (AssignmentOperator::Assign(_), Some((owner, Name::Literal(member)))) =
            (&assignment.operator, owner)
        {
            let position = Position::Assigned { owner, member };
            Self::coerce(assignment.rhs, &position, sites);
            self.place(assignment.rhs, position, sites);
        }
        if let AssignmentOperator::Assign(_) = assignment.operator {
            Self::destructured(
                assignment.lhs,
                Receiver::of(assignment.rhs.unparenthesized()),
                sites,
            );
        }
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, sites: &mut Sites) {
        match unary.operator {
            UnaryPrefixOperator::PreIncrement(_) | UnaryPrefixOperator::PreDecrement(_) => {
                sites.mark(unary.operand, Usage::Update);
            }
            UnaryPrefixOperator::StringCast(..) | UnaryPrefixOperator::BinaryCast(..) => {
                Self::convert(unary.operand, Conversion::Text, sites);
            }
            _ => {}
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, sites: &mut Sites) {
        sites.mark(unary.operand, Usage::Update);
    }

    fn walk_in_isset_construct(&self, isset: &'ast IssetConstruct<'arena>, sites: &mut Sites) {
        for value in &isset.values {
            sites.mark(value, Usage::Check);
        }
    }

    fn walk_in_empty_construct(&self, empty: &'ast EmptyConstruct<'arena>, sites: &mut Sites) {
        sites.mark(empty.value, Usage::Probe);
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, sites: &mut Sites) {
        for value in &unset.values {
            sites.mark(value, Usage::Remove);
        }
    }

    fn walk_in_binary(&self, binary: &'ast Binary<'arena>, sites: &mut Sites) {
        match binary.operator {
            BinaryOperator::NullCoalesce(_) => sites.mark(binary.lhs, Usage::Probe),
            BinaryOperator::StringConcat(_) => {
                Self::convert(binary.lhs, Conversion::Text, sites);
                Self::convert(binary.rhs, Conversion::Text, sites);
            }
            _ => {}
        }
    }

    fn walk_in_echo(&self, echo: &'ast Echo<'arena>, sites: &mut Sites) {
        for value in &echo.values {
            Self::convert(value, Conversion::Text, sites);
        }
    }

    fn walk_in_echo_tag(&self, echo: &'ast EchoTag<'arena>, sites: &mut Sites) {
        for value in &echo.values {
            Self::convert(value, Conversion::Text, sites);
        }
    }

    fn walk_in_print_construct(&self, print: &'ast PrintConstruct<'arena>, sites: &mut Sites) {
        Self::convert(print.value, Conversion::Text, sites);
    }

    fn walk_in_composite_string(&self, string: &'ast CompositeString<'arena>, sites: &mut Sites) {
        let parts = match string {
            CompositeString::ShellExecute(shell) => shell.parts.iter(),
            CompositeString::Interpolated(interpolated) => interpolated.parts.iter(),
            CompositeString::Document(document) => document.parts.iter(),
        };
        for part in parts {
            match part {
                StringPart::Expression(expression) => {
                    Self::convert(expression, Conversion::Text, sites);
                }
                StringPart::BracedExpression(braced) => {
                    Self::convert(braced.expression, Conversion::Text, sites);
                }
                StringPart::Literal(_) => {}
            }
        }
    }

    fn walk_in_declare_item(&self, item: &'ast DeclareItem<'arena>, sites: &mut Sites) {
        if item.name.value.eq_ignore_ascii_case(STRICT_TYPES)
            && let Expression::Literal(Literal::Integer(integer)) = item.value.unparenthesized()
        {
            sites.strict = integer.value == Some(1);
        }
    }

    fn walk_in_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        sites: &mut Sites,
    ) {
        let (Some(default), Some(body)) = (&parameter.default_value, sites.bodies.last()) else {
            return;
        };
        let position = Position::Defaulted {
            enclosing: body.enclosing.clone(),
            parameter: variable_name(parameter.variable.name),
        };
        self.place(default.value, position, sites);
    }

    fn walk_in_array_access(&self, access: &'ast ArrayAccess<'arena>, sites: &mut Sites) {
        let usage = sites.usage(access.span());
        Self::element_key(access, sites);
        Self::implicit(access.array, Implicit::Offset(usage), sites);
    }

    fn walk_in_array_append(&self, append: &'ast ArrayAppend<'arena>, sites: &mut Sites) {
        let usage = sites.usage(append.span());
        Self::implicit(append.array, Implicit::Offset(usage), sites);
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, sites: &mut Sites) {
        let iteration = match foreach.target {
            ForeachTarget::Value(_) => Iteration::Values,
            ForeachTarget::KeyValue(_) => Iteration::Entries,
        };
        Self::implicit(foreach.expression, Implicit::Iterated(iteration), sites);
        let target = match &foreach.target {
            ForeachTarget::Value(target) => target.value,
            ForeachTarget::KeyValue(target) => target.value,
        };
        let element = Receiver {
            span: target.span(),
            link: Link::Element {
                iterable: Box::new(Receiver::of(foreach.expression)),
            },
        };
        Self::destructured(target, element, sites);
    }

    fn walk_in_yield_from(&self, yielded: &'ast YieldFrom<'arena>, sites: &mut Sites) {
        Self::implicit(
            yielded.iterator,
            Implicit::Iterated(Iteration::Entries),
            sites,
        );
    }

    fn walk_in_variadic_array_element(
        &self,
        element: &'ast VariadicArrayElement<'arena>,
        sites: &mut Sites,
    ) {
        Self::implicit(element.value, Implicit::Iterated(Iteration::Entries), sites);
    }

    fn walk_in_clone(&self, cloned: &'ast Cloning<'arena>, sites: &mut Sites) {
        Self::implicit(cloned.object, Implicit::Cloned, sites);
    }

    fn walk_in_pipe(&self, pipe: &'ast Pipe<'arena>, sites: &mut Sites) {
        self.place(pipe.callable, Position::Invoked, sites);
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, sites: &mut Sites) {
        let Expression::Identifier(identifier) = call.function else {
            self.place(call.function, Position::Invoked, sites);
            let callee = Callee::Method {
                receiver: Receiver::of(call.function),
                member: Name::Literal(INVOKE.to_owned()),
            };
            self.arguments(&callee, &call.argument_list, sites);
            return;
        };
        let candidates = self.candidates(identifier);
        let first = call.argument_list.arguments.first().map(argument_value);
        self.implicit_call(&candidates, &call.argument_list, call.span(), sites);
        self.handed_arguments(&candidates, &call.argument_list, sites);
        let callee = Callee::Function(candidates);
        self.conventional(&callee, &call.argument_list, None, call.span(), sites);
        self.arguments(&callee, &call.argument_list, sites);
        self.call(callee, first, call.span(), sites);
    }

    fn walk_in_function_partial_application(
        &self,
        application: &'ast FunctionPartialApplication<'arena>,
        sites: &mut Sites,
    ) {
        let Expression::Identifier(identifier) = application.function else {
            self.place(application.function, Position::Invoked, sites);
            return;
        };
        let callee = Callee::Function(self.candidates(identifier));
        self.partial_arguments(&callee, &application.argument_list, sites);
        let first = Self::first_partial(&application.argument_list);
        self.call(callee, first, application.span(), sites);
    }

    fn walk_in_constant_access(&self, access: &'ast ConstantAccess<'arena>, sites: &mut Sites) {
        Self::push(
            sites,
            Site::Constant {
                candidates: self.candidates(&access.name),
            },
            access.span(),
        );
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, sites: &mut Sites) {
        Self::mark_via(&call.method, call.object, &call.argument_list, sites);
        if let Some(callee) = Self::method_callee(call.object, &call.method) {
            let via = Self::piped_via(&callee, call.object, call.span(), sites);
            self.conventional(&callee, &call.argument_list, via, call.span(), sites);
            self.arguments(&callee, &call.argument_list, sites);
            self.passed(
                &callee,
                &call.argument_list,
                Some(call.object),
                call.span(),
                sites,
            );
            Self::named_by_arguments(&callee, &call.argument_list, call.span(), sites);
            let first = call.argument_list.arguments.first().map(argument_value);
            self.call(callee, first, call.span(), sites);
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        sites: &mut Sites,
    ) {
        Self::mark_via(&call.method, call.object, &call.argument_list, sites);
        if let Some(callee) = Self::method_callee(call.object, &call.method) {
            let via = Self::piped_via(&callee, call.object, call.span(), sites);
            self.conventional(&callee, &call.argument_list, via, call.span(), sites);
            self.arguments(&callee, &call.argument_list, sites);
            self.passed(
                &callee,
                &call.argument_list,
                Some(call.object),
                call.span(),
                sites,
            );
            Self::named_by_arguments(&callee, &call.argument_list, call.span(), sites);
            let first = call.argument_list.arguments.first().map(argument_value);
            self.call(callee, first, call.span(), sites);
        }
    }

    fn walk_in_method_partial_application(
        &self,
        application: &'ast MethodPartialApplication<'arena>,
        sites: &mut Sites,
    ) {
        if let Some(callee) = Self::method_callee(application.object, &application.method) {
            self.partial_arguments(&callee, &application.argument_list, sites);
            let first = Self::first_partial(&application.argument_list);
            self.call(callee, first, application.span(), sites);
        }
    }

    fn walk_in_static_method_call(&self, call: &'ast StaticMethodCall<'arena>, sites: &mut Sites) {
        if let Some(callee) = self.static_callee(call.class, &call.method, sites) {
            self.conventional(&callee, &call.argument_list, None, call.span(), sites);
            self.arguments(&callee, &call.argument_list, sites);
            self.passed(&callee, &call.argument_list, None, call.span(), sites);
            Self::named_by_arguments(&callee, &call.argument_list, call.span(), sites);
            let first = call.argument_list.arguments.first().map(argument_value);
            self.call(callee, first, call.span(), sites);
        }
    }

    fn walk_in_static_method_partial_application(
        &self,
        application: &'ast StaticMethodPartialApplication<'arena>,
        sites: &mut Sites,
    ) {
        if let Some(callee) = self.static_callee(application.class, &application.method, sites) {
            self.partial_arguments(&callee, &application.argument_list, sites);
            let first = Self::first_partial(&application.argument_list);
            self.call(callee, first, application.span(), sites);
        }
    }

    fn walk_in_instantiation(&self, new: &'ast Instantiation<'arena>, sites: &mut Sites) {
        let callee = Callee::New(self.class_reference(new.class, sites));
        if let Some(arguments) = &new.argument_list {
            self.conventional(&callee, arguments, None, new.span(), sites);
            self.passed(&callee, arguments, None, new.span(), sites);
            self.arguments(&callee, arguments, sites);
            Self::named_by_arguments(&callee, arguments, new.span(), sites);
        }
        let site = Site::Call {
            callee,
            first_argument: None,
            supplied: Some(Supplied::of(new.argument_list.as_ref())),
            responded: Self::responded(sites, new.span()),
        };
        Self::push(sites, site, new.span());
    }

    fn walk_in_class_constant_access(
        &self,
        access: &'ast ClassConstantAccess<'arena>,
        sites: &mut Sites,
    ) {
        let member = match constant_name(&access.constant) {
            Some(Name::Literal(member))
                if member.as_bytes().eq_ignore_ascii_case(CLASS_CONSTANT) =>
            {
                return;
            }
            Some(member) => member,
            None => return,
        };
        let site = Site::ClassConstant {
            class: self.class_reference(access.class, sites),
            member,
        };
        Self::push(sites, site, access.span());
    }

    fn walk_in_property_access(&self, access: &'ast PropertyAccess<'arena>, sites: &mut Sites) {
        Self::property(access.object, &access.property, access.span(), sites);
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        sites: &mut Sites,
    ) {
        Self::property(access.object, &access.property, access.span(), sites);
    }

    fn walk_in_static_property_access(
        &self,
        access: &'ast StaticPropertyAccess<'arena>,
        sites: &mut Sites,
    ) {
        let member = match &access.property {
            Variable::Direct(direct) => Name::Literal(variable_name(direct.name)),
            Variable::Indirect(indirect) => Name::Dynamic(indirect.span()),
            Variable::Nested(nested) => Name::Dynamic(nested.span()),
        };
        let site = Site::StaticProperty {
            class: self.class_reference(access.class, sites),
            member,
        };
        Self::push(sites, site, access.span());
    }
}

const SPRINTF: &[u8] = b"sprintf";

#[derive(Clone, Default)]
struct Where {
    namespace: String,
    class: Option<String>,
    body: Option<u32>,
    offset: u32,
}

#[derive(Clone)]
struct Spelled<'arena> {
    expression: &'arena Expression<'arena>,
    at: Where,
}

#[derive(Clone)]
enum Issuer {
    Method { class: String, member: String },
    Function(String),
}

#[derive(Default)]
struct Writes<'arena> {
    values: BTreeMap<String, Vec<(u32, Option<&'arena Expression<'arena>>)>>,
    bound: BTreeSet<String>,
}

#[derive(Default)]
struct Prefixes<'arena> {
    methods: BTreeMap<(String, String), Vec<Spelled<'arena>>>,
    functions: BTreeMap<String, Vec<Spelled<'arena>>>,
    bodies: BTreeMap<u32, Writes<'arena>>,
    spells: Vec<Spelled<'arena>>,
    namespaces: Vec<String>,
    classes: Vec<Option<String>>,
    opened: Vec<u32>,
    owners: Vec<Option<Issuer>>,
}

impl<'arena> Prefixes<'arena> {
    fn at(&self, offset: u32) -> Where {
        return Where {
            namespace: self.namespaces.last().cloned().unwrap_or_default(),
            class: self.classes.last().cloned().flatten(),
            body: self.opened.last().copied(),
            offset,
        };
    }

    fn open(&mut self, span: Span, issuer: Option<Issuer>) {
        self.opened.push(span.start.offset);
        self.owners.push(issuer);
    }

    fn close(&mut self) {
        self.opened.pop();
        self.owners.pop();
    }

    fn writing(&mut self) -> Option<&mut Writes<'arena>> {
        let body = *self.opened.last()?;
        return Some(self.bodies.entry(body).or_default());
    }

    fn bind(&mut self, name: &str) {
        if let Some(writes) = self.writing() {
            writes.bound.insert(name.to_owned());
        }
    }

    fn bind_all(&mut self, expression: &Expression<'_>) {
        let mut names = Vec::new();
        bound_names(expression, &mut names);
        for name in names {
            self.bind(&name);
        }
    }

    fn write(&mut self, name: &str, value: Option<&'arena Expression<'arena>>, offset: u32) {
        if let Some(writes) = self.writing() {
            writes
                .values
                .entry(name.to_owned())
                .or_default()
                .push((offset, value));
        }
    }

    fn spell(&mut self, expression: &'arena Expression<'arena>) {
        let at = self.at(expression.span().start.offset);
        let spelled = Spelled { expression, at };
        match self.owners.last().cloned().flatten() {
            Some(Issuer::Method { class, member }) => {
                self.methods
                    .entry((class, member))
                    .or_default()
                    .push(spelled);
            }
            Some(Issuer::Function(name)) => {
                self.functions.entry(name).or_default().push(spelled);
            }
            None => {}
        }
    }

    fn settled(self) -> (Index<'arena>, Vec<Spelled<'arena>>) {
        let Self {
            methods,
            functions,
            bodies,
            spells,
            ..
        } = self;
        return (
            Index {
                methods,
                functions,
                bodies,
            },
            spells,
        );
    }
}

struct Index<'arena> {
    methods: BTreeMap<(String, String), Vec<Spelled<'arena>>>,
    functions: BTreeMap<String, Vec<Spelled<'arena>>>,
    bodies: BTreeMap<u32, Writes<'arena>>,
}

struct Prefixer<'n, 'i, 'arena> {
    names: &'n ResolvedNames<'arena>,
    index: &'i Index<'arena>,
    seen: BTreeSet<(u32, u32)>,
}

#[derive(Clone)]
enum Spelt {
    Whole(String),
    Head(String),
}

impl Spelt {
    fn text(&self) -> &str {
        return match self {
            Self::Whole(text) | Self::Head(text) => text,
        };
    }

    fn into_text(self) -> String {
        return match self {
            Self::Whole(text) | Self::Head(text) => text,
        };
    }

    fn whole(text: String) -> Option<Self> {
        return (!text.is_empty()).then_some(Self::Whole(text));
    }

    fn head(text: String) -> Option<Self> {
        return (!text.is_empty()).then_some(Self::Head(text));
    }
}

fn direct(expression: &Expression<'_>) -> Option<String> {
    let Expression::Variable(Variable::Direct(variable)) = expression.unparenthesized() else {
        return None;
    };
    return Some(variable_name(variable.name));
}

fn bound_names(expression: &Expression<'_>, names: &mut Vec<String>) {
    match expression.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => {
            names.push(variable_name(variable.name));
        }
        Expression::Array(array) => bound_elements(array.elements.iter(), names),
        Expression::LegacyArray(array) => bound_elements(array.elements.iter(), names),
        Expression::List(list) => bound_elements(list.elements.iter(), names),
        _ => {}
    }
}

fn bound_elements<'e, 'arena: 'e>(
    elements: impl Iterator<Item = &'e mago_syntax::cst::ArrayElement<'arena>>,
    names: &mut Vec<String>,
) {
    for element in elements {
        match element {
            mago_syntax::cst::ArrayElement::KeyValue(pair) => bound_names(pair.value, names),
            mago_syntax::cst::ArrayElement::Value(value) => bound_names(value.value, names),
            mago_syntax::cst::ArrayElement::Variadic(_)
            | mago_syntax::cst::ArrayElement::Missing(_) => {}
        }
    }
}

fn common(left: &str, right: &str) -> String {
    return left
        .chars()
        .zip(right.chars())
        .take_while(|(left, right)| return left == right)
        .map(|(left, _)| return left)
        .collect();
}

impl<'arena> Prefixer<'_, '_, 'arena> {
    fn of(&mut self, expression: &'arena Expression<'arena>, at: &Where) -> Option<Spelt> {
        let bounds = bounds(expression.span());
        if !self.seen.insert(bounds) {
            return None;
        }
        let found = self.spelled(expression.unparenthesized(), at);
        self.seen.remove(&bounds);
        return found;
    }

    fn spelled(&mut self, expression: &'arena Expression<'arena>, at: &Where) -> Option<Spelt> {
        return match expression {
            Expression::Literal(Literal::String(_)) => {
                return string_literal(expression).and_then(Spelt::whole);
            }
            Expression::MagicConstant(MagicConstant::Namespace(_)) => {
                return Spelt::whole(at.namespace.clone());
            }
            Expression::Binary(Binary {
                lhs,
                operator: BinaryOperator::StringConcat(_),
                rhs,
            }) => {
                let left = self.of(lhs, at)?;
                let Spelt::Whole(mut text) = left else {
                    return Some(left);
                };
                let Some(right) = self.of(rhs, at) else {
                    return Spelt::head(text);
                };
                text.push_str(right.text());
                return Some(match right {
                    Spelt::Whole(_) => Spelt::Whole(text),
                    Spelt::Head(_) => Spelt::Head(text),
                });
            }
            Expression::Variable(Variable::Direct(variable)) => {
                return self.assigned(&variable_name(variable.name), at);
            }
            Expression::Call(mago_syntax::cst::Call::Function(call)) => {
                return self.function(call, at);
            }
            Expression::Call(mago_syntax::cst::Call::StaticMethod(call)) => {
                return self.static_method(call, at);
            }
            _ => None,
        };
    }

    fn assigned(&mut self, name: &str, at: &Where) -> Option<Spelt> {
        let index = self.index;
        let writes = index.bodies.get(&at.body?)?;
        if writes.bound.contains(name) {
            return None;
        }
        let [(offset, value)] = writes.values.get(name)?.as_slice() else {
            return None;
        };
        if *offset >= at.offset {
            return None;
        }
        return self.of(
            (*value)?,
            &Where {
                offset: *offset,
                ..at.clone()
            },
        );
    }

    fn every(&mut self, returns: &[Spelled<'arena>]) -> Option<Spelt> {
        let mut texts = Vec::new();
        let mut whole = true;
        for spelled in returns {
            let next = self.of(spelled.expression, &spelled.at)?;
            whole &= matches!(next, Spelt::Whole(_));
            texts.push(next.into_text());
        }
        let mut shared: Option<String> = None;
        for text in &texts {
            shared = Some(shared.map_or_else(
                || return text.clone(),
                |current| return common(&current, text),
            ));
        }
        let shared = shared?;
        return if whole && texts.iter().all(|text| return *text == shared) {
            Spelt::whole(shared)
        } else {
            Spelt::head(shared)
        };
    }

    fn function(&mut self, call: &'arena FunctionCall<'arena>, at: &Where) -> Option<Spelt> {
        let Expression::Identifier(identifier) = call.function.unparenthesized() else {
            return None;
        };
        if identifier.last_segment().eq_ignore_ascii_case(SPRINTF) {
            return self.formatted(&call.argument_list, at);
        }
        let name = text(self.names.get(identifier)).to_ascii_lowercase();
        let index = self.index;
        return self.every(index.functions.get(&name)?);
    }

    fn formatted(&mut self, arguments: &'arena ArgumentList<'arena>, at: &Where) -> Option<Spelt> {
        let positional = arguments
            .arguments
            .iter()
            .all(|argument| return matches!(argument, Argument::Positional(_)));
        if !positional {
            return None;
        }
        let format =
            string_literal(argument_value(arguments.arguments.first()?).unparenthesized())?;
        let mut values = arguments.arguments.iter().skip(1);
        let mut prefix = String::new();
        let mut whole = true;
        let mut characters = format.chars();
        while let Some(character) = characters.next() {
            if character != '%' {
                prefix.push(character);
                continue;
            }
            match characters.next() {
                Some('%') => prefix.push('%'),
                Some('s') => {
                    let Some(value) = values.next().and_then(|argument| {
                        return self.of(argument_value(argument), at);
                    }) else {
                        whole = false;
                        break;
                    };
                    match value {
                        Spelt::Whole(text) => prefix.push_str(&text),
                        Spelt::Head(text) => {
                            prefix.push_str(&text);
                            whole = false;
                            break;
                        }
                    }
                }
                Some(_) | None => {
                    whole = false;
                    break;
                }
            }
        }
        return if whole {
            Spelt::whole(prefix)
        } else {
            Spelt::head(prefix)
        };
    }

    fn static_method(
        &mut self,
        call: &'arena StaticMethodCall<'arena>,
        at: &Where,
    ) -> Option<Spelt> {
        let ClassLikeMemberSelector::Identifier(member) = &call.method else {
            return None;
        };
        let class = match call.class.unparenthesized() {
            Expression::Self_(_) | Expression::Static(_) => at.class.clone()?,
            Expression::Identifier(identifier) => text(self.names.get(identifier)),
            _ => return None,
        };
        let key = (
            class.to_ascii_lowercase(),
            text(member.value).to_ascii_lowercase(),
        );
        let index = self.index;
        return self.every(index.methods.get(&key)?);
    }
}

fn prefix<'arena>(
    expression: &'arena Expression<'arena>,
    at: &Where,
    names: &ResolvedNames<'arena>,
    index: &Index<'arena>,
) -> Option<String> {
    return Prefixer {
        names,
        index,
        seen: BTreeSet::new(),
    }
    .of(expression, at)
    .map(|spelt| return spelt.into_text());
}

struct PrefixCollector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl PrefixCollector<'_, '_> {
    fn resolved(&self, name: &LocalIdentifier<'_>) -> String {
        return text(self.names.resolve(name).unwrap_or(name.value));
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Prefixes<'arena>> for PrefixCollector<'_, 'arena> {
    fn walk_in_namespace(
        &self,
        namespace: &'ast Namespace<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.namespaces.push(
            namespace
                .name
                .map_or_else(String::new, |name| return text(name.value())),
        );
    }

    fn walk_out_namespace(&self, _: &'ast Namespace<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.namespaces.pop();
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.classes.push(Some(self.resolved(&class.name)));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes
            .classes
            .push(Some(self.resolved(&enumeration.name)));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.classes.push(Some(self.resolved(&used.name)));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, prefixes: &mut Prefixes<'arena>) {
        let issuer = prefixes.classes.last().cloned().flatten().map(|class| {
            return Issuer::Method {
                class: class.to_ascii_lowercase(),
                member: text(method.name.value).to_ascii_lowercase(),
            };
        });
        prefixes.open(method.span(), issuer);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.close();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, prefixes: &mut Prefixes<'arena>) {
        let name = self.resolved(&function.name).to_ascii_lowercase();
        prefixes.open(function.span(), Some(Issuer::Function(name)));
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.close();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.open(closure.span(), None);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, prefixes: &mut Prefixes<'arena>) {
        prefixes.close();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.open(arrow.span(), None);
    }

    fn walk_out_arrow_function(
        &self,
        _: &'ast ArrowFunction<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.close();
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, prefixes: &mut Prefixes<'arena>) {
        if let Some(value) = statement.value {
            prefixes.spell(value);
        }
    }

    fn walk_in_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.bind(&variable_name(parameter.variable.name));
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        let Some(name) = direct(assignment.lhs) else {
            prefixes.bind_all(assignment.lhs);
            return;
        };
        match assignment.operator {
            AssignmentOperator::Assign(_) => {
                prefixes.write(&name, Some(assignment.rhs), assignment.span().start.offset);
            }
            _ => prefixes.write(&name, None, assignment.span().start.offset),
        }
    }

    fn walk_in_unary_prefix(
        &self,
        unary: &'ast UnaryPrefix<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::PreIncrement(_) | UnaryPrefixOperator::PreDecrement(_)
        ) && let Some(name) = direct(unary.operand)
        {
            prefixes.write(&name, None, unary.span().start.offset);
        }
    }

    fn walk_in_unary_postfix(
        &self,
        unary: &'ast UnaryPostfix<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        if let Some(name) = direct(unary.operand) {
            prefixes.write(&name, None, unary.span().start.offset);
        }
    }

    fn walk_in_foreach_value_target(
        &self,
        target: &'ast ForeachValueTarget<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.bind_all(target.value);
    }

    fn walk_in_foreach_key_value_target(
        &self,
        target: &'ast ForeachKeyValueTarget<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.bind_all(target.key);
        prefixes.bind_all(target.value);
    }

    fn walk_in_try_catch_clause(
        &self,
        clause: &'ast TryCatchClause<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        if let Some(variable) = &clause.variable {
            prefixes.bind(&variable_name(variable.name));
        }
    }

    fn walk_in_global(&self, global: &'ast Global<'arena>, prefixes: &mut Prefixes<'arena>) {
        for variable in &global.variables {
            if let Variable::Direct(direct) = variable {
                prefixes.bind(&variable_name(direct.name));
            }
        }
    }

    fn walk_in_static(&self, r#static: &'ast Static<'arena>, prefixes: &mut Prefixes<'arena>) {
        for item in &r#static.items {
            prefixes.bind(&variable_name(item.variable().name));
        }
    }

    fn walk_in_closure_use_clause_variable(
        &self,
        variable: &'ast ClosureUseClauseVariable<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        prefixes.bind(&variable_name(variable.variable.name));
    }

    fn walk_in_instantiation(
        &self,
        new: &'ast Instantiation<'arena>,
        prefixes: &mut Prefixes<'arena>,
    ) {
        let at = prefixes.at(new.class.span().start.offset);
        prefixes.spells.push(Spelled {
            expression: new.class,
            at,
        });
    }
}

fn class_prefixes<'arena>(
    names: &ResolvedNames<'arena>,
    program: &Program<'arena>,
) -> BTreeMap<u32, String> {
    let mut prefixes = Prefixes::default();
    PrefixCollector { names }.walk_program(program, &mut prefixes);
    let (index, spells) = prefixes.settled();
    let mut found = BTreeMap::new();
    for spelled in spells {
        if let Some(prefix) = prefix(spelled.expression, &spelled.at, names, &index) {
            found.insert(spelled.expression.span().start.offset, prefix);
        }
    }
    return found;
}

#[derive(Debug, Clone, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub(crate) enum Dynamism {
    #[default]
    Absent,
    Receivers(BTreeSet<String>),
    Open,
}

impl Dynamism {
    fn add(&mut self, receiver: Option<String>) {
        let Some(class) = receiver else {
            *self = Self::Open;
            return;
        };
        match self {
            Self::Absent => *self = Self::Receivers(BTreeSet::from([class])),
            Self::Receivers(classes) => {
                classes.insert(class);
            }
            Self::Open => {}
        }
    }
}

#[derive(Clone, Default)]
struct Lineage {
    class: Option<String>,
    parent: Option<String>,
}

#[derive(Default)]
struct Dynamics {
    lineages: Vec<Lineage>,
    placed: BTreeSet<(u32, u32)>,
    destructured: BTreeSet<(u32, u32)>,
    dynamism: Dynamism,
}

const fn bounds(span: Span) -> (u32, u32) {
    return (span.start.offset, span.end.offset);
}

impl Dynamics {
    fn lineage(&self) -> Lineage {
        return self.lineages.last().cloned().unwrap_or_default();
    }

    fn place(&mut self, expression: &Expression<'_>) {
        self.placed
            .insert(bounds(expression.unparenthesized().span()));
    }

    fn destructure(&mut self, target: &Expression<'_>) {
        let elements = match target.unparenthesized() {
            Expression::Array(array) => array.elements.as_slice(),
            Expression::LegacyArray(array) => array.elements.as_slice(),
            Expression::List(list) => list.elements.as_slice(),
            _ => return,
        };
        self.destructured
            .insert(bounds(target.unparenthesized().span()));
        for element in elements {
            match element {
                mago_syntax::cst::ArrayElement::KeyValue(pair) => self.destructure(pair.value),
                mago_syntax::cst::ArrayElement::Value(value) => self.destructure(value.value),
                mago_syntax::cst::ArrayElement::Variadic(_)
                | mago_syntax::cst::ArrayElement::Missing(_) => {}
            }
        }
    }
}

struct DynamicCollector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl DynamicCollector<'_, '_> {
    fn enter(
        &self,
        name: &LocalIdentifier<'_>,
        extends: Option<&Extends<'_>>,
        dynamics: &mut Dynamics,
    ) {
        let class = text(self.names.resolve(name).unwrap_or(name.value));
        let parent = extends
            .and_then(|extends| return extends.types.first())
            .map(|parent| return text(self.names.get(parent)));
        dynamics.lineages.push(Lineage {
            class: Some(class),
            parent,
        });
    }

    fn class_named(&self, class: &Expression<'_>, lineage: &Lineage) -> Option<String> {
        return match class.unparenthesized() {
            Expression::Identifier(identifier) => Some(text(self.names.get(identifier))),
            Expression::Self_(_) | Expression::Static(_) => lineage.class.clone(),
            Expression::Parent(_) => lineage.parent.clone(),
            _ => None,
        };
    }

    fn object_class(object: &Expression<'_>, lineage: &Lineage) -> Option<String> {
        if is_this(object.unparenthesized()) {
            return lineage.class.clone();
        }
        return None;
    }

    fn holder_class(&self, holder: &Expression<'_>, lineage: &Lineage) -> Option<String> {
        let holder = holder.unparenthesized();
        if let Expression::Access(Access::ClassConstant(access)) = holder
            && let ClassLikeConstantSelector::Identifier(constant) = &access.constant
            && constant.value.eq_ignore_ascii_case(CLASS_CONSTANT)
        {
            return self.class_named(access.class, lineage);
        }
        if let Some(class) = string_literal(holder) {
            return match ClassReference::relative(&class) {
                Some(ClassReference::Parent(_)) => lineage.parent.clone(),
                Some(_) => lineage.class.clone(),
                None => Some(class.trim_start_matches('\\').to_owned()),
            };
        }
        return Self::object_class(holder, lineage);
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Dynamics> for DynamicCollector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, dynamics: &mut Dynamics) {
        self.enter(&class.name, class.extends.as_ref(), dynamics);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, dynamics: &mut Dynamics) {
        dynamics.lineages.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, dynamics: &mut Dynamics) {
        self.enter(&enumeration.name, None, dynamics);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, dynamics: &mut Dynamics) {
        dynamics.lineages.pop();
    }

    fn walk_in_trait(&self, _: &'ast Trait<'arena>, dynamics: &mut Dynamics) {
        dynamics.lineages.push(Lineage::default());
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, dynamics: &mut Dynamics) {
        dynamics.lineages.pop();
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, dynamics: &mut Dynamics) {
        dynamics.lineages.push(Lineage::default());
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, dynamics: &mut Dynamics) {
        dynamics.lineages.pop();
    }

    fn walk_in_positional_argument(
        &self,
        argument: &'ast PositionalArgument<'arena>,
        dynamics: &mut Dynamics,
    ) {
        dynamics.place(argument.value);
    }

    fn walk_in_named_argument(
        &self,
        argument: &'ast NamedArgument<'arena>,
        dynamics: &mut Dynamics,
    ) {
        dynamics.place(argument.value);
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, dynamics: &mut Dynamics) {
        if let Some(value) = statement.value {
            dynamics.place(value);
        }
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, dynamics: &mut Dynamics) {
        dynamics.place(arrow.expression);
    }

    fn walk_in_pipe(&self, pipe: &'ast Pipe<'arena>, dynamics: &mut Dynamics) {
        dynamics.place(pipe.callable);
    }

    fn walk_in_property_concrete_item(
        &self,
        item: &'ast PropertyConcreteItem<'arena>,
        dynamics: &mut Dynamics,
    ) {
        dynamics.place(item.value);
    }

    fn walk_in_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        dynamics: &mut Dynamics,
    ) {
        if let Some(default) = &parameter.default_value {
            dynamics.place(default.value);
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, dynamics: &mut Dynamics) {
        if !matches!(assignment.operator, AssignmentOperator::Assign(_)) {
            return;
        }
        match assignment.lhs.unparenthesized() {
            Expression::Access(Access::Property(_) | Access::StaticProperty(_)) => {
                dynamics.place(assignment.rhs);
            }
            target => dynamics.destructure(target),
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, dynamics: &mut Dynamics) {
        match &foreach.target {
            ForeachTarget::Value(target) => dynamics.destructure(target.value),
            ForeachTarget::KeyValue(target) => {
                dynamics.destructure(target.key);
                dynamics.destructure(target.value);
            }
        }
    }

    fn walk_in_expression(&self, expression: &'ast Expression<'arena>, dynamics: &mut Dynamics) {
        let Some(naming) = naming(expression) else {
            return;
        };
        let lineage = dynamics.lineage();
        let receiver = match naming {
            Naming::Object(object) => Self::object_class(object, &lineage),
            Naming::Class(class) => self.class_named(class, &lineage),
            Naming::Pair(holder) => {
                let span = bounds(expression.span());
                if dynamics.destructured.contains(&span) {
                    return;
                }
                if dynamics.placed.contains(&span) {
                    self.holder_class(holder, &lineage)
                } else {
                    None
                }
            }
            Naming::Unbounded => None,
        };
        dynamics.dynamism.add(receiver);
    }
}

pub(crate) fn dynamism(program: &Program<'_>, names: &ResolvedNames<'_>) -> Dynamism {
    let mut dynamics = Dynamics::default();
    DynamicCollector { names }.walk_program(program, &mut dynamics);
    return dynamics.dynamism;
}
