use std::collections::BTreeSet;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::get_iterable_value_parameter;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrowFunction, Assignment, Class,
    ClassLikeMemberSelector, Closure, Enum, Expression, Foreach, ForeachTarget, Function,
    FunctionCall, Identifier, Instantiation, LiteralString, LocalIdentifier, Method, MethodCall,
    NamedArgument, NullSafeMethodCall, PartialApplication, PartialArgument, PartialArgumentList,
    PositionalArgument, Program, PropertyHook, PropertyHookBody, PropertyHookConcreteBody, Return,
    StaticMethodCall, Trait, UnaryPostfix, UnaryPrefix, UnaryPrefixOperator, Unset, YieldPair,
    YieldValue,
};
use mago_syntax::walker::Walker;

use super::bodies::{CONSTRUCTOR, written_targets};
use super::reads::{Holder, holder};
use crate::syntax::{Slot, argument_value, function_name, member_name};
use crate::types::{Classes, Reading, classes_of, literal_strings};

const ARRAY_WALKERS: [&[u8]; 2] = [b"array_walk", b"array_walk_recursive"];
const ARRAY_STORAGES: [&str; 2] = ["ArrayObject", "ArrayIterator"];
const EXCHANGE_ARRAY: &[u8] = b"exchangeArray";
const OFFSET_SET: &[u8] = b"offsetSet";
const NEW_INSTANCE: &[u8] = b"newInstance";
const NEW_INSTANCE_ARGS: &[u8] = b"newInstanceArgs";
const INVOKE: &[u8] = b"invoke";
const INVOKE_ARGS: &[u8] = b"invokeArgs";
const GET_CLOSURE: &[u8] = b"getClosure";
const REFLECTION_CLASS: &str = "ReflectionClass";
const REFLECTION_METHOD: &str = "ReflectionMethod";
const WALKED: &str = "array";
const INSTANCE_ARGUMENTS: &str = "args";
const INVOKED_OBJECT: &str = "object";
const OFFSET_KEY: &str = "key";

pub(crate) struct Storages<'c> {
    codebase: &'c CodebaseMetadata,
    classes: Vec<String>,
}

impl<'c> Storages<'c> {
    pub(crate) fn of(codebase: &'c CodebaseMetadata) -> Self {
        let classes = ARRAY_STORAGES
            .iter()
            .flat_map(|root| {
                let descendants: Vec<String> = codebase
                    .get_all_descendants(root.as_bytes())
                    .iter()
                    .map(ToString::to_string)
                    .collect();
                return std::iter::once((*root).to_owned()).chain(descendants);
            })
            .collect();
        return Self { codebase, classes };
    }

    fn exactly(&self, class: &str) -> bool {
        return ARRAY_STORAGES.iter().any(|root| {
            return class.eq_ignore_ascii_case(root)
                || self
                    .codebase
                    .is_instance_of(class.as_bytes(), root.as_bytes());
        });
    }

    fn below(&self, class: &str) -> bool {
        return self.classes.iter().any(|storage| {
            return storage.eq_ignore_ascii_case(class)
                || self
                    .codebase
                    .is_instance_of(storage.as_bytes(), class.as_bytes());
        });
    }

    fn traits_of(&self, class: &str) -> BTreeSet<String> {
        let mut pending: Vec<String> = std::iter::once(class.to_owned())
            .chain(
                self.codebase
                    .get_class_like(class.as_bytes())
                    .into_iter()
                    .flat_map(|metadata| return metadata.all_parent_classes.iter())
                    .map(ToString::to_string),
            )
            .collect();
        let mut traits = BTreeSet::new();
        while let Some(next) = pending.pop() {
            let Some(metadata) = self.codebase.get_class_like(next.as_bytes()) else {
                continue;
            };
            pending.extend(
                metadata
                    .used_traits
                    .iter()
                    .map(ToString::to_string)
                    .filter(|used| return traits.insert(used.to_ascii_lowercase())),
            );
        }
        return traits;
    }

    fn may_be(&self, class: &str) -> bool {
        return self.codebase.get_class_like(class.as_bytes()).is_none()
            || self.below(class)
            || self.using(class);
    }

    fn using(&self, used: &str) -> bool {
        let used = used.to_ascii_lowercase();
        return self
            .classes
            .iter()
            .any(|storage| return self.traits_of(storage).contains(&used));
    }
}

enum Enclosing {
    Class(String),
    Trait(String),
    Unknown,
}

enum Stored {
    Yes,
    No,
    Dynamic,
}

#[derive(Default)]
struct Passed {
    subjects: Vec<Span>,
    spreads: Vec<Span>,
    opaque: bool,
}

impl Passed {
    fn of(arguments: &ArgumentList<'_>) -> Self {
        let mut passed = Self::default();
        for argument in &arguments.arguments {
            let value = argument_value(argument).span();
            match argument {
                Argument::Positional(positional) if positional.ellipsis.is_some() => {
                    passed.spreads.push(value);
                }
                Argument::Positional(_) | Argument::Named(_) => passed.subjects.push(value),
            }
        }
        return passed;
    }

    fn selected(arguments: &ArgumentList<'_>, selects: impl Fn(&Slot) -> bool) -> Self {
        let mut passed = Self::default();
        for (position, argument) in arguments.arguments.iter().enumerate() {
            let value = argument_value(argument).span();
            match argument {
                Argument::Positional(positional) if positional.ellipsis.is_some() => {
                    passed.spreads.push(value);
                }
                Argument::Positional(_) | Argument::Named(_) => {
                    if selects(&Slot::of(position, argument)) {
                        passed.subjects.push(value);
                    }
                }
            }
        }
        return passed;
    }

    fn bound(arguments: &ArgumentList<'_>, position: usize, name: &str) -> Self {
        return Self::selected(arguments, |slot| return slot.binds(position, name, false));
    }

    fn arrayed(arguments: &ArgumentList<'_>, position: usize) -> Self {
        let bound = Self::bound(arguments, position, INSTANCE_ARGUMENTS);
        return Self {
            subjects: Vec::new(),
            spreads: bound.subjects,
            opaque: !bound.spreads.is_empty(),
        };
    }

    fn partial(arguments: &PartialArgumentList<'_>) -> Self {
        let mut passed = Self::default();
        for argument in &arguments.arguments {
            match argument {
                PartialArgument::Positional(positional) if positional.ellipsis.is_some() => {
                    passed.spreads.push(positional.value.span());
                }
                PartialArgument::Positional(positional) => {
                    passed.subjects.push(positional.value.span());
                }
                PartialArgument::Named(named) => passed.subjects.push(named.value.span()),
                PartialArgument::NamedPlaceholder(_)
                | PartialArgument::Placeholder(_)
                | PartialArgument::VariadicPlaceholder(_) => {}
            }
        }
        return passed;
    }

    const fn opaque() -> Self {
        return Self {
            subjects: Vec::new(),
            spreads: Vec::new(),
            opaque: true,
        };
    }

    const fn is_empty(&self) -> bool {
        return self.subjects.is_empty() && self.spreads.is_empty() && !self.opaque;
    }

    fn extend(&mut self, passed: Self) {
        self.subjects.extend(passed.subjects);
        self.spreads.extend(passed.spreads);
        self.opaque |= passed.opaque;
    }

    fn holders(
        &self,
        artifacts: &AnalysisArtifacts,
        codebase: &CodebaseMetadata,
    ) -> impl Iterator<Item = Holder> {
        return self
            .subjects
            .iter()
            .map(|span| return holder(artifacts, *span))
            .chain(
                self.spreads
                    .iter()
                    .map(|span| return elements(artifacts, codebase, *span)),
            )
            .chain(self.opaque.then_some(Holder::Unknown));
    }
}

fn elements(artifacts: &AnalysisArtifacts, codebase: &CodebaseMetadata, span: Span) -> Holder {
    let Some(union) = artifacts.get_expression_type(&span) else {
        return Holder::Unknown;
    };
    let mut classes = Vec::new();
    for atomic in union.types.iter() {
        let Some(value) = get_iterable_value_parameter(atomic, codebase) else {
            return Holder::Unknown;
        };
        match classes_of(&value, None, Reading::Objects) {
            Classes::Known(known) => classes.extend(known),
            Classes::Open(_) => return Holder::Unknown,
        }
    }
    return Holder::Objects(classes);
}

fn reflection(codebase: &CodebaseMetadata, class: &str, reflector: &str) -> bool {
    return class.eq_ignore_ascii_case(reflector)
        || codebase.get_class_like(class.as_bytes()).is_none()
        || codebase.is_instance_of(class.as_bytes(), reflector.as_bytes())
        || codebase.is_instance_of(reflector.as_bytes(), class.as_bytes());
}

fn method_reflection(
    artifacts: &AnalysisArtifacts,
    codebase: &CodebaseMetadata,
    receiver: Span,
) -> bool {
    return artifacts
        .get_expression_type(&receiver)
        .is_none_or(|union| {
            return match classes_of(union, None, Reading::Objects) {
                Classes::Open(_) => true,
                Classes::Known(classes) => classes
                    .iter()
                    .any(|class| return reflection(codebase, class, REFLECTION_METHOD)),
            };
        });
}

fn reflected(
    artifacts: &AnalysisArtifacts,
    codebase: &CodebaseMetadata,
    receiver: Span,
) -> Option<Classes> {
    let Some(union) = artifacts.get_expression_type(&receiver) else {
        return Some(Classes::Open(Vec::new()));
    };
    let mut constructed = Vec::new();
    let mut open = false;
    let mut reflecting = false;
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Object(TObject::Named(named)) => {
                let name = named.name.to_string();
                let intersected = named
                    .intersection_types
                    .iter()
                    .flat_map(|types| return types.iter())
                    .any(|extra| {
                        return !matches!(extra, TAtomic::Object(TObject::Named(other))
                            if !reflection(codebase, &other.name.to_string(), REFLECTION_CLASS));
                    });
                if !reflection(codebase, &name, REFLECTION_CLASS) && !intersected {
                    continue;
                }
                reflecting = true;
                let parameter = named
                    .get_type_parameters()
                    .and_then(<[_]>::first)
                    .filter(|_| return name.eq_ignore_ascii_case(REFLECTION_CLASS) && !intersected);
                let Some(parameter) = parameter else {
                    open = true;
                    continue;
                };
                match classes_of(parameter, None, Reading::Objects) {
                    Classes::Known(classes) => constructed.extend(classes),
                    Classes::Open(classes) => {
                        constructed.extend(classes);
                        open = true;
                    }
                }
            }
            TAtomic::Object(TObject::Enum(_))
            | TAtomic::Null
            | TAtomic::Void
            | TAtomic::Never
            | TAtomic::Scalar(_)
            | TAtomic::Array(_)
            | TAtomic::Resource(_) => {}
            _ => {
                reflecting = true;
                open = true;
            }
        }
    }
    if !reflecting {
        return None;
    }
    return Some(if open {
        Classes::Open(constructed)
    } else {
        Classes::Known(constructed)
    });
}

enum Constructor {
    Named(Span),
    Reflected(Span),
    Unknown,
}

impl Constructor {
    fn classes(
        &self,
        artifacts: &AnalysisArtifacts,
        codebase: &CodebaseMetadata,
    ) -> Option<Classes> {
        return match self {
            Self::Named(class) => Some(artifacts.get_expression_type(class).map_or_else(
                || return Classes::Open(Vec::new()),
                |union| return classes_of(union, None, Reading::ClassNames),
            )),
            Self::Reflected(receiver) => reflected(artifacts, codebase, *receiver),
            Self::Unknown => Some(Classes::Open(Vec::new())),
        };
    }
}

struct Built {
    constructor: Constructor,
    passed: Passed,
}

struct Invoked {
    receiver: Option<Span>,
    passed: Passed,
}

#[derive(Clone)]
pub(crate) enum Reach {
    Blind,
    Global,
    Class(String),
}

pub(crate) struct Walk {
    pub(crate) holder: Holder,
    pub(crate) reach: Reach,
}

impl Walk {
    const fn blind(holder: Holder) -> Self {
        return Self {
            holder,
            reach: Reach::Blind,
        };
    }
}

#[derive(Default)]
pub(crate) struct Walked {
    pub(crate) holders: Vec<Walk>,
    pub(crate) untyped: Vec<Walk>,
}

enum Key {
    Named(String),
    Typed(Span),
    Unknown,
}

impl Key {
    fn of_member(selector: &ClassLikeMemberSelector<'_>) -> Self {
        return match (member_name(selector), selector) {
            (Some(name), _) => Self::Named(String::from_utf8_lossy(name).into_owned()),
            (None, ClassLikeMemberSelector::Variable(variable)) => Self::Typed(variable.span()),
            (None, ClassLikeMemberSelector::Expression(selector)) => {
                Self::Typed(selector.expression.span())
            }
            (
                None,
                ClassLikeMemberSelector::Identifier(_) | ClassLikeMemberSelector::Missing(_),
            ) => Self::Unknown,
        };
    }

    fn of_offset(arguments: &ArgumentList<'_>) -> Self {
        return Passed::bound(arguments, 0, OFFSET_KEY)
            .subjects
            .first()
            .map_or(Self::Unknown, |key| return Self::Typed(*key));
    }
}

struct Receiver {
    object: Span,
    key: Key,
}

fn unmangled(key: &str) -> String {
    return key.rsplit('\0').next().unwrap_or(key).to_owned();
}

#[derive(Default, Clone)]
pub(crate) struct Through {
    total: bool,
    names: BTreeSet<String>,
}

impl Through {
    pub(crate) const fn total() -> Self {
        return Self {
            total: true,
            names: BTreeSet::new(),
        };
    }

    pub(crate) const fn is_total(&self) -> bool {
        return self.total;
    }

    pub(crate) fn covers(&self, property: &str) -> bool {
        return self.total || self.names.contains(property);
    }

    pub(crate) fn extend(&mut self, other: Self) {
        self.total |= other.total;
        self.names.extend(other.names);
    }

    fn key(&mut self, artifacts: &AnalysisArtifacts, key: &Key) {
        match key {
            Key::Named(name) => {
                self.names.insert(name.clone());
            }
            Key::Typed(span) => {
                let names = artifacts
                    .get_expression_type(span)
                    .map(|union| return (literal_strings(union), union.types.len()));
                match names {
                    Some((names, atomics)) if names.len() == atomics => {
                        self.names
                            .extend(names.iter().map(|name| return unmangled(name)));
                    }
                    _ => self.total = true,
                }
            }
            Key::Unknown => self.total = true,
        }
    }
}

#[derive(Default)]
pub(crate) struct Walks {
    passed: Passed,
    iterated: Vec<(Span, Reach)>,
    built: Vec<Built>,
    invoked: Vec<Invoked>,
    receivers: Vec<Receiver>,
    written_through: bool,
}

impl Walks {
    pub(crate) const fn is_empty(&self) -> bool {
        return self.passed.is_empty()
            && self.iterated.is_empty()
            && self.built.is_empty()
            && self.invoked.is_empty();
    }

    pub(crate) const fn may_write_through(&self) -> bool {
        return self.written_through || !self.receivers.is_empty();
    }

    fn pass(&mut self, passed: Passed) {
        self.passed.extend(passed);
    }

    fn build(&mut self, constructor: Constructor, passed: Passed) {
        self.built.push(Built {
            constructor,
            passed,
        });
    }

    fn invoke(&mut self, receiver: Option<&Expression<'_>>, passed: Passed) {
        self.invoked.push(Invoked {
            receiver: receiver.map(|receiver| return receiver.unparenthesized().span()),
            passed,
        });
    }

    fn receive(&mut self, object: &Expression<'_>, key: Key) {
        self.receivers.push(Receiver {
            object: object.unparenthesized().span(),
            key,
        });
    }

    fn write(&mut self, target: &Expression<'_>) {
        written_targets(target, &mut |written| {
            let (object, key) = match written {
                Expression::ArrayAccess(access) => (access.array, Key::Typed(access.index.span())),
                Expression::ArrayAppend(append) => (append.array, Key::Unknown),
                Expression::Access(Access::Property(access)) => {
                    (access.object, Key::of_member(&access.property))
                }
                Expression::Access(Access::NullSafeProperty(access)) => {
                    (access.object, Key::of_member(&access.property))
                }
                _ => return,
            };
            self.receive(object, key);
        });
    }

    pub(crate) fn through(
        &self,
        artifacts: &AnalysisArtifacts,
        storages: &Storages<'_>,
    ) -> Through {
        let mut through = Through {
            total: self.written_through,
            names: BTreeSet::new(),
        };
        for receiver in &self.receivers {
            let stored = artifacts
                .get_expression_type(&receiver.object)
                .is_none_or(|union| {
                    return match classes_of(union, None, Reading::Objects) {
                        Classes::Open(_) => true,
                        Classes::Known(classes) => {
                            classes.iter().any(|class| return storages.may_be(class))
                        }
                    };
                });
            if stored {
                through.key(artifacts, &receiver.key);
            }
        }
        return through;
    }

    pub(crate) fn holders(&self, artifacts: &AnalysisArtifacts, storages: &Storages<'_>) -> Walked {
        let codebase = storages.codebase;
        let mut walked = Walked {
            holders: self
                .passed
                .holders(artifacts, codebase)
                .map(Walk::blind)
                .chain(self.iterated.iter().map(|(span, reach)| {
                    return Walk {
                        holder: holder(artifacts, *span),
                        reach: reach.clone(),
                    };
                }))
                .collect(),
            untyped: Vec::new(),
        };
        for invoked in &self.invoked {
            if invoked
                .receiver
                .is_none_or(|receiver| return method_reflection(artifacts, codebase, receiver))
            {
                walked
                    .holders
                    .extend(invoked.passed.holders(artifacts, codebase).map(Walk::blind));
            }
        }
        for built in &self.built {
            let Some(classes) = built.constructor.classes(artifacts, codebase) else {
                continue;
            };
            let (named, open) = match &classes {
                Classes::Known(named) => (named, false),
                Classes::Open(named) => (named, true),
            };
            let holders = if named.iter().any(|class| return storages.below(class)) {
                &mut walked.holders
            } else if open {
                &mut walked.untyped
            } else {
                continue;
            };
            holders.extend(built.passed.holders(artifacts, codebase).map(Walk::blind));
        }
        return walked;
    }
}

struct Walking {
    enclosing: Vec<Enclosing>,
    scopes: Vec<Reach>,
    references: Vec<bool>,
    walks: Walks,
}

impl Walking {
    fn reach(&self) -> Reach {
        return self.scopes.last().cloned().unwrap_or(Reach::Blind);
    }

    fn returns_reference(&self) -> bool {
        return self.references.last().copied().unwrap_or(false);
    }
}

struct WalkFinder<'s, 'c, 'n, 'arena> {
    storages: &'s Storages<'c>,
    names: &'n ResolvedNames<'arena>,
}

fn named(name: &[u8], among: &[&[u8]]) -> bool {
    let name = name.strip_prefix(b"\\").unwrap_or(name);
    return among
        .iter()
        .any(|known| return name.eq_ignore_ascii_case(known));
}

fn by_reference(target: &Expression<'_>) -> bool {
    let mut found = false;
    written_targets(target, &mut |written| {
        found |= matches!(
            written,
            Expression::UnaryPrefix(UnaryPrefix {
                operator: UnaryPrefixOperator::Reference(_),
                ..
            })
        );
    });
    return found;
}

fn writing_member(selector: &ClassLikeMemberSelector<'_>) -> bool {
    return member_name(selector).is_none_or(|name| {
        return named(name, &[EXCHANGE_ARRAY, CONSTRUCTOR.as_bytes()]);
    });
}

fn offset_writing(selector: &ClassLikeMemberSelector<'_>) -> bool {
    return member_name(selector).is_none_or(|name| return named(name, &[OFFSET_SET]));
}

fn invoking(
    selector: &ClassLikeMemberSelector<'_>,
    arguments: &ArgumentList<'_>,
) -> Option<Passed> {
    let Some(name) = member_name(selector) else {
        let mut passed = Passed::of(arguments);
        passed.extend(Passed::arrayed(arguments, 1));
        return Some(passed);
    };
    if named(name, &[INVOKE]) {
        return Some(Passed::selected(arguments, |slot| {
            return !slot.binds(0, INVOKED_OBJECT, false);
        }));
    }
    if named(name, &[INVOKE_ARGS]) {
        return Some(Passed::arrayed(arguments, 1));
    }
    return named(name, &[GET_CLOSURE]).then(Passed::opaque);
}

fn instancing(selector: &ClassLikeMemberSelector<'_>) -> Option<&'static [u8]> {
    let name = member_name(selector)?;
    return [NEW_INSTANCE, NEW_INSTANCE_ARGS]
        .into_iter()
        .find(|instancing| return named(name, &[instancing]));
}

impl WalkFinder<'_, '_, '_, '_> {
    fn resolved(&self, identifier: &Identifier<'_>) -> String {
        return String::from_utf8_lossy(self.names.get(identifier)).into_owned();
    }

    fn declared(&self, name: &LocalIdentifier<'_>) -> String {
        return String::from_utf8_lossy(self.names.resolve(name).unwrap_or(name.value))
            .into_owned();
    }

    fn stores(&self, class: &Expression<'_>, walking: &Walking) -> Stored {
        let storages = self.storages;
        let stored = match (class, walking.enclosing.last()) {
            (Expression::Identifier(identifier), _) => storages.exactly(&self.resolved(identifier)),
            (Expression::Self_(_), Some(Enclosing::Class(enclosing))) => {
                storages.exactly(enclosing)
            }
            (Expression::Static(_), Some(Enclosing::Class(enclosing))) => storages.below(enclosing),
            (Expression::Parent(_), Some(Enclosing::Class(enclosing))) => storages
                .codebase
                .get_class_like(enclosing.as_bytes())
                .and_then(|metadata| return metadata.direct_parent_class)
                .is_some_and(|parent| return storages.exactly(&parent.to_string())),
            (
                Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_),
                Some(Enclosing::Trait(used)),
            ) => storages.using(used),
            (
                Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_),
                Some(Enclosing::Unknown) | None,
            ) => true,
            _ => return Stored::Dynamic,
        };
        return if stored { Stored::Yes } else { Stored::No };
    }

    fn construct(&self, class: &Expression<'_>, passed: Passed, walking: &mut Walking) {
        match self.stores(class, walking) {
            Stored::Yes => walking.walks.pass(passed),
            Stored::No => {}
            Stored::Dynamic => walking
                .walks
                .build(Constructor::Named(class.span()), passed),
        }
    }

    fn call(
        object: &Expression<'_>,
        method: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        walking: &mut Walking,
    ) {
        if writing_member(method) {
            walking.walks.pass(Passed::of(arguments));
        }
        if offset_writing(method) {
            let key = if member_name(method).is_some() {
                Key::of_offset(arguments)
            } else {
                Key::Unknown
            };
            walking.walks.receive(object, key);
        }
        if let Some(passed) = invoking(method, arguments) {
            walking.walks.invoke(Some(object), passed);
        }
        let passed = match instancing(method) {
            Some(NEW_INSTANCE) => Passed::of(arguments),
            Some(_) => Passed::arrayed(arguments, 0),
            None => return,
        };
        walking.walks.build(
            Constructor::Reflected(object.unparenthesized().span()),
            passed,
        );
    }

    fn static_call(
        &self,
        class: &Expression<'_>,
        method: &ClassLikeMemberSelector<'_>,
        walking: &mut Walking,
    ) -> bool {
        let stored = !matches!(self.stores(class, walking), Stored::No);
        walking.walks.written_through |= stored && offset_writing(method);
        return stored && writing_member(method);
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Walking> for WalkFinder<'_, '_, '_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, walking: &mut Walking) {
        let declared = self.declared(&class.name);
        walking.scopes.push(Reach::Class(declared.clone()));
        walking.enclosing.push(Enclosing::Class(declared));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.enclosing.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, walking: &mut Walking) {
        walking.scopes.push(Reach::Blind);
        walking
            .enclosing
            .push(Enclosing::Trait(self.declared(&used.name)));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.enclosing.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, walking: &mut Walking) {
        let declared = self.declared(&enumeration.name);
        walking.scopes.push(Reach::Class(declared.clone()));
        walking.enclosing.push(Enclosing::Class(declared));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.enclosing.pop();
    }

    fn walk_in_anonymous_class(&self, class: &'ast AnonymousClass<'arena>, walking: &mut Walking) {
        let stored = class.extends.as_ref().is_some_and(|extends| {
            return extends
                .types
                .iter()
                .any(|parent| return self.storages.exactly(&self.resolved(parent)));
        });
        if stored && let Some(arguments) = &class.argument_list {
            walking.walks.pass(Passed::partial(arguments));
        }
        walking.scopes.push(Reach::Blind);
        walking.enclosing.push(Enclosing::Unknown);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.enclosing.pop();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, walking: &mut Walking) {
        walking.scopes.push(Reach::Global);
        walking.references.push(function.ampersand.is_some());
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.references.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, walking: &mut Walking) {
        walking.references.push(method.ampersand.is_some());
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, walking: &mut Walking) {
        walking.references.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, walking: &mut Walking) {
        walking.scopes.push(Reach::Blind);
        walking.enclosing.push(Enclosing::Unknown);
        walking.references.push(closure.ampersand.is_some());
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.enclosing.pop();
        walking.references.pop();
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, walking: &mut Walking) {
        let reference = arrow.ampersand.is_some();
        if reference {
            walking.walks.write(arrow.expression);
        }
        walking.scopes.push(Reach::Blind);
        walking.enclosing.push(Enclosing::Unknown);
        walking.references.push(reference);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, walking: &mut Walking) {
        walking.scopes.pop();
        walking.enclosing.pop();
        walking.references.pop();
    }

    fn walk_in_property_hook(&self, hook: &'ast PropertyHook<'arena>, walking: &mut Walking) {
        let reference = hook.ampersand.is_some();
        if reference
            && let PropertyHookBody::Concrete(PropertyHookConcreteBody::Expression(body)) =
                &hook.body
        {
            walking.walks.write(body.expression);
        }
        walking.references.push(reference);
    }

    fn walk_out_property_hook(&self, _: &'ast PropertyHook<'arena>, walking: &mut Walking) {
        walking.references.pop();
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, walking: &mut Walking) {
        if walking.returns_reference()
            && let Some(value) = statement.value
        {
            walking.walks.write(value);
        }
    }

    fn walk_in_yield_value(&self, yielded: &'ast YieldValue<'arena>, walking: &mut Walking) {
        if walking.returns_reference()
            && let Some(value) = yielded.value
        {
            walking.walks.write(value);
        }
    }

    fn walk_in_yield_pair(&self, yielded: &'ast YieldPair<'arena>, walking: &mut Walking) {
        if walking.returns_reference() {
            walking.walks.write(yielded.value);
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, walking: &mut Walking) {
        walking.walks.write(assignment.lhs);
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, walking: &mut Walking) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::Reference(_)
                | UnaryPrefixOperator::PreIncrement(_)
                | UnaryPrefixOperator::PreDecrement(_)
        ) {
            walking.walks.write(unary.operand);
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, walking: &mut Walking) {
        walking.walks.write(unary.operand);
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, walking: &mut Walking) {
        for value in &unset.values {
            walking.walks.write(value);
        }
    }

    fn walk_in_positional_argument(
        &self,
        argument: &'ast PositionalArgument<'arena>,
        walking: &mut Walking,
    ) {
        walking.walks.write(argument.value);
    }

    fn walk_in_named_argument(&self, argument: &'ast NamedArgument<'arena>, walking: &mut Walking) {
        walking.walks.write(argument.value);
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, walking: &mut Walking) {
        let value = match &foreach.target {
            ForeachTarget::Value(target) => target.value,
            ForeachTarget::KeyValue(target) => {
                walking.walks.write(target.key);
                target.value
            }
        };
        walking.walks.write(value);
        if by_reference(value) {
            let reach = walking.reach();
            walking
                .walks
                .iterated
                .push((foreach.expression.span(), reach));
            walking.walks.receive(foreach.expression, Key::Unknown);
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, walking: &mut Walking) {
        if function_name(call.function).is_some_and(|name| return named(name, &ARRAY_WALKERS)) {
            let walked = Passed::bound(&call.argument_list, 0, WALKED);
            walking
                .walks
                .receivers
                .extend(walked.subjects.iter().map(|subject| {
                    return Receiver {
                        object: *subject,
                        key: Key::Unknown,
                    };
                }));
            walking.walks.written_through |= !walked.spreads.is_empty();
            walking.walks.pass(walked);
        }
    }

    fn walk_in_instantiation(
        &self,
        instantiation: &'ast Instantiation<'arena>,
        walking: &mut Walking,
    ) {
        if let Some(arguments) = &instantiation.argument_list {
            self.construct(instantiation.class, Passed::of(arguments), walking);
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, walking: &mut Walking) {
        Self::call(call.object, &call.method, &call.argument_list, walking);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        walking: &mut Walking,
    ) {
        Self::call(call.object, &call.method, &call.argument_list, walking);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        walking: &mut Walking,
    ) {
        if self.static_call(call.class, &call.method, walking) {
            self.construct(call.class, Passed::of(&call.argument_list), walking);
        }
    }

    fn walk_in_partial_application(
        &self,
        partial: &'ast PartialApplication<'arena>,
        walking: &mut Walking,
    ) {
        let writes = match partial {
            PartialApplication::Function(partial) => function_name(partial.function)
                .is_none_or(|name| return named(name, &ARRAY_WALKERS)),
            PartialApplication::Method(partial) => {
                if offset_writing(&partial.method) {
                    walking.walks.receive(partial.object, Key::Unknown);
                }
                if member_name(&partial.method)
                    .is_none_or(|name| return named(name, &[INVOKE, INVOKE_ARGS, GET_CLOSURE]))
                {
                    walking.walks.invoke(Some(partial.object), Passed::opaque());
                }
                if instancing(&partial.method).is_some() {
                    walking.walks.build(
                        Constructor::Reflected(partial.object.unparenthesized().span()),
                        Passed::opaque(),
                    );
                }
                writing_member(&partial.method)
            }
            PartialApplication::StaticMethod(partial) => {
                self.static_call(partial.class, &partial.method, walking)
            }
        };
        walking.walks.passed.opaque |= writes;
    }

    fn walk_in_literal_string(&self, string: &'ast LiteralString<'arena>, walking: &mut Walking) {
        let Some(value) = string.value else {
            return;
        };
        let member = value
            .rsplit(|byte| return *byte == b':' || *byte == b'\\')
            .next()
            .unwrap_or(value);
        walking.walks.passed.opaque |= named(member, &ARRAY_WALKERS)
            || named(member, &[EXCHANGE_ARRAY, CONSTRUCTOR.as_bytes()]);
        walking.walks.written_through |= named(member, &[OFFSET_SET]);
        if named(member, &[NEW_INSTANCE, NEW_INSTANCE_ARGS]) {
            walking.walks.build(Constructor::Unknown, Passed::opaque());
        }
        if named(member, &[INVOKE, INVOKE_ARGS, GET_CLOSURE]) {
            walking.walks.invoke(None, Passed::opaque());
        }
    }
}

pub(crate) fn walks(
    storages: &Storages<'_>,
    names: &ResolvedNames<'_>,
    program: &Program<'_>,
) -> Walks {
    let mut walking = Walking {
        enclosing: Vec::new(),
        scopes: Vec::new(),
        references: Vec::new(),
        walks: Walks::default(),
    };
    WalkFinder { storages, names }.walk_program(program, &mut walking);
    return walking.walks;
}
