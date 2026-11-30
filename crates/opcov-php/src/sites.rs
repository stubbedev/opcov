use std::collections::BTreeMap;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::{build_synthetic_name, get_anonymous_class_name};
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, ArgumentList, ArrowFunction, Assignment, AssignmentOperator, Binary,
    BinaryOperator, Class, ClassConstantAccess, ClassLikeConstantSelector, ClassLikeMemberSelector,
    Closure, CompositeString, ConstantAccess, Echo, EchoTag, EmptyConstruct, Enum, Expression,
    Function, FunctionCall, FunctionPartialApplication, Identifier, Instantiation, IssetConstruct,
    Literal, LocalIdentifier, Method, MethodCall, MethodPartialApplication, ModifierSequenceExt,
    NullSafeMethodCall, NullSafePropertyAccess, PartialArgument, PartialArgumentList, Pipe,
    PrintConstruct, Program, PropertyAccess, PropertyConcreteItem, Return, StaticMethodCall,
    StaticMethodPartialApplication, StaticPropertyAccess, StringPart, Trait, UnaryPostfix,
    UnaryPrefix, UnaryPrefixOperator, Unset, Variable,
};
use mago_syntax::walker::Walker;
use mago_word::Word;

use crate::syntax::{
    CLASS_CONSTANT, Slot, argument_value, callable_pair, class_or_string, is_this, string_literal,
};
use crate::types::Dispatch;

const JSON_ENCODE: &str = "json_encode";
const INVOKE: &str = "__invoke";

#[derive(Debug, Clone)]
pub(crate) enum ClassReference {
    Named(String),
    Own,
    Late,
    Parent(Option<String>),
    UsersParent,
    Expression(Span),
}

impl ClassReference {
    pub(crate) const fn dispatch(&self) -> Dispatch {
        return match self {
            Self::Named(_) | Self::Own | Self::Parent(_) | Self::UsersParent => Dispatch::Exact,
            Self::Late | Self::Expression(_) => Dispatch::Late,
        };
    }

    pub(crate) const fn is_relative(&self) -> bool {
        return matches!(
            self,
            Self::Own | Self::Late | Self::Parent(_) | Self::UsersParent
        );
    }
}

#[derive(Debug, Clone)]
pub(crate) enum Link {
    This,
    Property {
        object: Box<Receiver>,
        member: String,
    },
    Other,
}

#[derive(Debug, Clone)]
pub(crate) struct Receiver {
    pub(crate) span: Span,
    pub(crate) link: Link,
}

impl Receiver {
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

#[derive(Debug, Clone)]
pub(crate) struct FirstArgument {
    pub(crate) span: Span,
    pub(crate) literal: Option<String>,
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
    Argument { callee: Callee, slot: Slot },
    Invoked,
    Returned(Enclosing),
    Assigned { owner: Holder, member: String },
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
pub(crate) enum Conversion {
    Text,
    Json,
}

#[derive(Debug, Clone)]
pub(crate) enum Site {
    Call {
        callee: Callee,
        first_argument: Option<FirstArgument>,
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
}

#[derive(Default)]
pub(crate) struct Sites {
    frames: Vec<Frame>,
    bodies: Vec<Body>,
    usages: BTreeMap<(u32, u32), Usage>,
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
            _ => {}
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

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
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

fn names_dynamically(expression: &Expression<'_>) -> bool {
    let selected = |selector: &ClassLikeMemberSelector<'_>| {
        return matches!(name(selector), Some(Name::Dynamic(_)));
    };
    return match expression {
        Expression::Call(mago_syntax::cst::Call::Method(call)) => selected(&call.method),
        Expression::Call(mago_syntax::cst::Call::NullSafeMethod(call)) => selected(&call.method),
        Expression::Call(mago_syntax::cst::Call::StaticMethod(call)) => selected(&call.method),
        Expression::PartialApplication(mago_syntax::cst::PartialApplication::Method(call)) => {
            selected(&call.method)
        }
        Expression::PartialApplication(mago_syntax::cst::PartialApplication::StaticMethod(
            call,
        )) => selected(&call.method),
        Expression::Access(Access::Property(access)) => selected(&access.property),
        Expression::Access(Access::NullSafeProperty(access)) => selected(&access.property),
        Expression::Access(Access::ClassConstant(access)) => {
            matches!(constant_name(&access.constant), Some(Name::Dynamic(_)))
        }
        Expression::Access(Access::StaticProperty(access)) => {
            !matches!(access.property, Variable::Direct(_))
        }
        other => callable_pair(other)
            .is_some_and(|(_, method)| return matches!(method_name(method), Name::Dynamic(_))),
    };
}

const fn converts(expression: &Expression<'_>) -> bool {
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
            Expression::Parent(_) => {
                let frame = sites.frame();
                if frame.in_trait {
                    ClassReference::UsersParent
                } else {
                    ClassReference::Parent(frame.parent)
                }
            }
            other => ClassReference::Expression(other.span()),
        };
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
            return Holder::Class(ClassReference::Named(
                class.trim_start_matches('\\').to_owned(),
            ));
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
            Expression::Literal(Literal::String(_)) => {
                string_literal(expression.unparenthesized()).map(Callable::Text)
            }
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
            self.place(argument_value(argument), position_of, sites);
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

    fn convert(expression: &Expression<'_>, conversion: Conversion, sites: &mut Sites) {
        let value = expression.unparenthesized();
        if !converts(value) {
            return;
        }
        let site = Site::Converted {
            value: Receiver::of(value),
            conversion,
        };
        Self::push(sites, site, value.span());
    }

    fn function_named(&self, candidates: &[String], wanted: &str) -> bool {
        return candidates
            .iter()
            .find(|candidate| return self.codebase.get_function(candidate.as_bytes()).is_some())
            .is_some_and(|found| return found.eq_ignore_ascii_case(wanted));
    }

    fn open(sites: &mut Sites, enclosing: Enclosing, calling: Calling) {
        sites.bodies.push(Body { enclosing, calling });
    }

    fn closure_name(&self, span: Span) -> Word {
        return build_synthetic_name("closure", self.file, span);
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
            };
            Self::push(sites, site, span);
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Sites> for Collector<'_, 'arena> {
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
        Self::open(sites, enclosing, calling);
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
        Self::open(sites, Enclosing::Function(resolved), Calling::Class);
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
        );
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
        let enclosing = Enclosing::Closure(self.closure_name(arrow.span()));
        self.place(
            arrow.expression,
            Position::Returned(enclosing.clone()),
            sites,
        );
        Self::open(sites, enclosing, calling);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, sites: &mut Sites) {
        sites.bodies.pop();
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, sites: &mut Sites) {
        let (Some(value), Some(body)) = (statement.value, sites.bodies.last()) else {
            return;
        };
        let position = Position::Returned(body.enclosing.clone());
        self.place(value, position, sites);
    }

    fn walk_in_property_concrete_item(
        &self,
        item: &'ast PropertyConcreteItem<'arena>,
        sites: &mut Sites,
    ) {
        let position = Position::Assigned {
            owner: Holder::Class(ClassReference::Own),
            member: text(item.variable.name).trim_start_matches('$').to_owned(),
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
                    Name::Literal(text(direct.name).trim_start_matches('$').to_owned()),
                )),
                Variable::Indirect(_) | Variable::Nested(_) => None,
            },
            _ => None,
        };
        if let (AssignmentOperator::Assign(_), Some((owner, Name::Literal(member)))) =
            (&assignment.operator, owner)
        {
            self.place(assignment.rhs, Position::Assigned { owner, member }, sites);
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
        if self.function_named(&candidates, JSON_ENCODE)
            && let Some(value) = first
        {
            Self::convert(value, Conversion::Json, sites);
        }
        let callee = Callee::Function(candidates);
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
        if let Some(callee) = Self::method_callee(call.object, &call.method) {
            self.arguments(&callee, &call.argument_list, sites);
            let first = call.argument_list.arguments.first().map(argument_value);
            self.call(callee, first, call.span(), sites);
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        sites: &mut Sites,
    ) {
        if let Some(callee) = Self::method_callee(call.object, &call.method) {
            self.arguments(&callee, &call.argument_list, sites);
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
            self.arguments(&callee, &call.argument_list, sites);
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
            self.arguments(&callee, arguments, sites);
        }
        self.call(callee, None, new.span(), sites);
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
            Variable::Direct(direct) => {
                Name::Literal(text(direct.name).trim_start_matches('$').to_owned())
            }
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

struct Dynamic;

impl<'ast, 'arena> Walker<'ast, 'arena, bool> for Dynamic {
    fn walk_in_expression(&self, expression: &'ast Expression<'arena>, found: &mut bool) {
        *found = *found || names_dynamically(expression);
    }
}

pub(crate) fn names_members_dynamically(program: &Program<'_>) -> bool {
    let mut found = false;
    Dynamic.walk_program(program, &mut found);
    return found;
}
