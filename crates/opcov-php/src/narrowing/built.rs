use std::collections::{BTreeMap, BTreeSet};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    AnonymousClass, Argument, ArgumentList, ArrayElement, Class, ClassLikeMemberSelector, Enum,
    Expression, FunctionCall, Instantiation, Method, MethodCall, NullSafeMethodCall,
    PartialArgument, Program, StaticMethodCall, Trait, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::syntax::{argument_value, class_constant, string_literal};

const CONSTRUCTOR: &[u8] = b"__construct";
const TO_STRING: &[u8] = b"__tostring";
const MAKERS: [&[u8]; 2] = [b"make", b"makeWith"];
const RESOLVERS: [&[u8]; 2] = [b"app", b"resolve"];
const PARAMETERS: &[u8] = b"parameters";

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Made {
    Class(String),
    Descendants(String),
    ParentOf(String),
    Dynamic(u32, u32),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Construction {
    New {
        made: Made,
        arity: Option<usize>,
        arguments: Arguments,
    },
    Make {
        made: Made,
        names: Option<BTreeSet<String>>,
        via: Via,
    },
    Parent {
        child: String,
        positional: Vec<Option<String>>,
        named: BTreeMap<String, Option<String>>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Arguments {
    Unread,
    Spans(Vec<(u32, u32)>),
    Typed(Vec<Option<Vec<String>>>),
}

impl Arguments {
    fn typed(&self, typing: &Typing<'_>) -> Self {
        let Self::Spans(spans) = self else {
            return self.clone();
        };
        return Self::Typed(
            spans
                .iter()
                .map(|(start, end)| return (typing.objects)(*start, *end))
                .collect(),
        );
    }

    fn fit(&self, codebase: &CodebaseMetadata, class: &str) -> bool {
        let Self::Typed(types) = self else {
            return true;
        };
        return objects_fit(codebase, class, types);
    }
}

pub(crate) fn required_parameters(function: &FunctionLikeMetadata) -> usize {
    return function
        .parameters
        .iter()
        .filter(|parameter| {
            return !parameter.flags.has_default() && !parameter.flags.is_variadic();
        })
        .count();
}

pub(crate) fn constructs(
    codebase: &CodebaseMetadata,
    class: &str,
    arity: Option<usize>,
    objects: &[Option<Vec<String>>],
) -> bool {
    let enough = codebase
        .get_declaring_method(class.as_bytes(), CONSTRUCTOR)
        .is_none_or(|constructor| {
            return arity.is_none_or(|arity| return arity >= required_parameters(constructor));
        });
    return enough && objects_fit(codebase, class, objects);
}

fn objects_fit(codebase: &CodebaseMetadata, class: &str, types: &[Option<Vec<String>>]) -> bool {
    let Some(constructor) = codebase.get_declaring_method(class.as_bytes(), CONSTRUCTOR) else {
        return true;
    };
    return types
        .iter()
        .zip(&constructor.parameters)
        .all(|(argument, parameter)| {
            let Some(argument) = argument else {
                return true;
            };
            let Some(declared) = parameter.get_type_declaration_metadata() else {
                return true;
            };
            return argument.iter().any(|given| {
                return declared
                    .type_union
                    .types
                    .iter()
                    .any(|atomic| return accepts_object(codebase, atomic, given));
            });
        });
}

fn accepts_object(codebase: &CodebaseMetadata, atomic: &TAtomic, given: &str) -> bool {
    return match atomic {
        TAtomic::Object(TObject::Named(named)) => may_be(codebase, given, &named.name.to_string()),
        TAtomic::Scalar(scalar) => {
            !(scalar.is_bool() || scalar.is_int() || scalar.is_float())
                && stringable(codebase, given)
        }
        TAtomic::Array(_)
        | TAtomic::Null
        | TAtomic::Resource(_)
        | TAtomic::Never
        | TAtomic::Void => false,
        _ => true,
    };
}

fn stringable(codebase: &CodebaseMetadata, class: &str) -> bool {
    let declares = |class: &[u8]| return codebase.get_declaring_method(class, TO_STRING).is_some();
    return declares(class.as_bytes())
        || codebase
            .get_all_descendants(class.as_bytes())
            .iter()
            .any(|descendant| return declares(descendant.as_bytes()));
}

fn may_be(codebase: &CodebaseMetadata, given: &str, wanted: &str) -> bool {
    return is(codebase, given, wanted)
        || is(codebase, wanted, given)
        || codebase
            .get_all_descendants(given.as_bytes())
            .iter()
            .any(|descendant| return is(codebase, &descendant.to_string(), wanted));
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Via {
    Function,
    Receiver(u32, u32),
    Class(String),
}

pub(crate) struct Typing<'t> {
    pub(crate) class_names: &'t dyn Fn(u32, u32) -> Option<Vec<String>>,
    pub(crate) objects: &'t dyn Fn(u32, u32) -> Option<Vec<String>>,
    pub(crate) container: &'t dyn Fn(&str) -> bool,
}

impl Via {
    fn contains(&self, typing: &Typing<'_>) -> bool {
        return match self {
            Self::Function => true,
            Self::Receiver(start, end) => (typing.objects)(*start, *end).is_none_or(|classes| {
                return classes.iter().any(|class| return (typing.container)(class));
            }),
            Self::Class(class) => (typing.container)(class),
        };
    }
}

pub(crate) enum Filled<'b> {
    Explicitly,
    ByContainer(Vec<Forwarded<'b>>),
}

pub(crate) struct Forwarded<'b> {
    pub(crate) child: &'b str,
    pub(crate) parameter: &'b str,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Built(BTreeSet<Construction>);

pub(crate) struct Injected<'p> {
    pub(crate) class: &'p str,
    pub(crate) parameter: &'p str,
    pub(crate) position: usize,
    pub(crate) required: usize,
}

fn is(codebase: &CodebaseMetadata, child: &str, parent: &str) -> bool {
    return child.eq_ignore_ascii_case(parent)
        || codebase.is_instance_of(child.as_bytes(), parent.as_bytes());
}

fn inherits_constructor(codebase: &CodebaseMetadata, from: &str, class: &str) -> bool {
    return codebase
        .get_declaring_method_class(from.as_bytes(), CONSTRUCTOR)
        .is_some_and(|declaring| {
            return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
        });
}

impl Made {
    fn builds(&self, codebase: &CodebaseMetadata, class: &str) -> bool {
        return match self {
            Self::Class(made) => {
                made.eq_ignore_ascii_case(class)
                    || is(codebase, made, class) && inherits_constructor(codebase, made, class)
            }
            Self::Descendants(made) => {
                is(codebase, class, made)
                    || is(codebase, made, class) && inherits_constructor(codebase, made, class)
            }
            Self::ParentOf(child) => codebase
                .get_class_like(child.as_bytes())
                .and_then(|child| return child.direct_parent_class)
                .is_some_and(|parent| {
                    return parent.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                }),
            Self::Dynamic(..) | Self::Unknown => true,
        };
    }

    const fn unknown(&self) -> bool {
        return matches!(self, Self::Dynamic(..) | Self::Unknown);
    }

    fn resolved(&self, typing: &Typing<'_>) -> Vec<Self> {
        let Self::Dynamic(start, end) = self else {
            return vec![self.clone()];
        };
        return (typing.class_names)(*start, *end).map_or_else(
            || return vec![Self::Unknown],
            |classes| return classes.into_iter().map(Self::Descendants).collect(),
        );
    }
}

fn forwarded_parent(codebase: &CodebaseMetadata, child: &str, class: &str) -> bool {
    return codebase
        .get_class_like(child.as_bytes())
        .and_then(|child| return child.direct_parent_class)
        .and_then(|parent| {
            return codebase.get_declaring_method_class(parent.as_bytes(), CONSTRUCTOR);
        })
        .is_some_and(|declaring| {
            return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
        });
}

impl Built {
    pub(crate) fn extend(&mut self, other: Self) {
        self.0.extend(other.0);
    }

    pub(crate) fn needs_types(&self) -> bool {
        return self.0.iter().any(|construction| {
            return matches!(
                construction,
                Construction::New {
                    made: Made::Dynamic(..),
                    ..
                } | Construction::Make {
                    made: Made::Dynamic(..),
                    ..
                } | Construction::Make {
                    via: Via::Receiver(..),
                    ..
                }
            );
        });
    }

    pub(crate) fn resolved(&self, typing: &Typing<'_>) -> Self {
        let mut resolved = BTreeSet::new();
        for construction in &self.0 {
            match construction {
                Construction::New {
                    made,
                    arity,
                    arguments,
                } => {
                    resolved.extend(made.resolved(typing).into_iter().map(|made| {
                        let arguments = if made.unknown() {
                            arguments.typed(typing)
                        } else {
                            Arguments::Unread
                        };
                        return Construction::New {
                            made,
                            arity: *arity,
                            arguments,
                        };
                    }));
                }
                Construction::Make { made, names, via } => {
                    if !via.contains(typing) {
                        continue;
                    }
                    resolved.extend(made.resolved(typing).into_iter().map(|made| {
                        return Construction::Make {
                            made,
                            names: names.clone(),
                            via: Via::Function,
                        };
                    }));
                }
                Construction::Parent { .. } => {
                    resolved.insert(construction.clone());
                }
            }
        }
        return Self(resolved);
    }

    pub(crate) fn fills<'b>(
        &'b self,
        codebase: &CodebaseMetadata,
        injected: &Injected<'_>,
    ) -> Filled<'b> {
        let mut forwarded = Vec::new();
        for construction in &self.0 {
            let explicit = match construction {
                Construction::New {
                    made,
                    arity,
                    arguments,
                } => {
                    made.builds(codebase, injected.class)
                        && (!made.unknown()
                            || arity.is_none_or(|arity| return arity >= injected.required)
                                && arguments.fit(codebase, injected.class))
                }
                Construction::Make { made, names, .. } => {
                    made.builds(codebase, injected.class)
                        && names
                            .as_ref()
                            .is_none_or(|names| return names.contains(injected.parameter))
                }
                Construction::Parent {
                    child,
                    positional,
                    named,
                } => {
                    if !forwarded_parent(codebase, child, injected.class) {
                        continue;
                    }
                    let argument = positional
                        .get(injected.position)
                        .or_else(|| return named.get(injected.parameter));
                    if let Some(Some(parameter)) = argument {
                        forwarded.push(Forwarded { child, parameter });
                        false
                    } else {
                        true
                    }
                }
            };
            if explicit {
                return Filled::Explicitly;
            }
        }
        return Filled::ByContainer(forwarded);
    }
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn spans(arguments: Option<&ArgumentList<'_>>) -> Vec<(u32, u32)> {
    let mut spans = Vec::new();
    for argument in arguments
        .into_iter()
        .flat_map(|arguments| return arguments.arguments.iter())
    {
        let Argument::Positional(positional) = argument else {
            break;
        };
        if positional.ellipsis.is_some() {
            break;
        }
        let span = positional.value.span();
        spans.push((span.start.offset, span.end.offset));
    }
    return spans;
}

pub(crate) fn arity(arguments: Option<&ArgumentList<'_>>) -> Option<usize> {
    let Some(arguments) = arguments else {
        return Some(0);
    };
    let mut count = 0_usize;
    for argument in &arguments.arguments {
        match argument {
            Argument::Positional(positional) if positional.ellipsis.is_some() => return None,
            Argument::Positional(_) | Argument::Named(_) => count = count.saturating_add(1),
        }
    }
    return Some(count);
}

fn keys(expression: &Expression<'_>) -> Option<BTreeSet<String>> {
    let elements = match expression.unparenthesized() {
        Expression::Array(array) => array.elements.as_slice(),
        Expression::LegacyArray(array) => array.elements.as_slice(),
        _ => return None,
    };
    return elements
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::KeyValue(pair) => string_literal(pair.key.unparenthesized()),
                ArrayElement::Value(_) | ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {
                    None
                }
            };
        })
        .collect();
}

#[derive(Default)]
struct Collecting {
    classes: Vec<Option<String>>,
    parameters: Vec<BTreeSet<Vec<u8>>>,
    built: Built,
}

fn forwarding(
    child: String,
    arguments: &ArgumentList<'_>,
    collecting: &Collecting,
) -> Construction {
    let parameters = collecting.parameters.last();
    let forwarded = |value: &Expression<'_>| {
        return match value.unparenthesized() {
            Expression::Variable(Variable::Direct(variable))
                if parameters
                    .is_some_and(|parameters| return parameters.contains(variable.name)) =>
            {
                Some(text(
                    variable.name.strip_prefix(b"$").unwrap_or(variable.name),
                ))
            }
            _ => None,
        };
    };
    let mut positional = Vec::new();
    let mut named = BTreeMap::new();
    for argument in &arguments.arguments {
        match argument {
            Argument::Positional(argument) if argument.ellipsis.is_some() => break,
            Argument::Positional(argument) => positional.push(forwarded(argument.value)),
            Argument::Named(argument) => {
                named.insert(text(argument.name.value), forwarded(argument.value));
            }
        }
    }
    return Construction::Parent {
        child,
        positional,
        named,
    };
}

impl Collecting {
    fn own(&self) -> Option<&String> {
        return self.classes.last().and_then(Option::as_ref);
    }

    fn record(&mut self, construction: Construction) {
        self.built.0.insert(construction);
    }
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl Collector<'_, '_> {
    fn enter(&self, name: &mago_syntax::cst::LocalIdentifier<'_>, collecting: &mut Collecting) {
        collecting
            .classes
            .push(Some(text(self.names.resolve(name).unwrap_or(name.value))));
    }

    fn made(&self, class: &Expression<'_>, collecting: &Collecting) -> Made {
        let own = collecting.own().cloned();
        return match class {
            Expression::Identifier(identifier) => Made::Class(text(self.names.get(identifier))),
            Expression::Self_(_) => own.map_or(Made::Unknown, Made::Class),
            Expression::Static(_) => own.map_or(Made::Unknown, Made::Descendants),
            Expression::Parent(_) => own.map_or(Made::Unknown, Made::ParentOf),
            Expression::AnonymousClass(anonymous) => Self::extended(anonymous, self.names),
            dynamic => {
                let span = dynamic.span();
                Made::Dynamic(span.start.offset, span.end.offset)
            }
        };
    }

    fn extended(anonymous: &AnonymousClass<'_>, names: &ResolvedNames<'_>) -> Made {
        return anonymous
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map_or(Made::Unknown, |parent| {
                return Made::Class(text(names.get(parent)));
            });
    }

    fn made_with_parameters(
        &self,
        via: Via,
        arguments: &ArgumentList<'_>,
        collecting: &mut Collecting,
    ) {
        let Some(first) = arguments.arguments.first() else {
            return;
        };
        let parameters = arguments
            .arguments
            .iter()
            .enumerate()
            .find_map(|(position, argument)| {
                return match argument {
                    Argument::Positional(positional) if position == 1 => Some(positional.value),
                    Argument::Named(named) if named.name.value == PARAMETERS => Some(named.value),
                    Argument::Positional(_) | Argument::Named(_) => None,
                };
            });
        let Some(parameters) = parameters else {
            return;
        };
        let value = argument_value(first);
        let made = class_constant(self.names, value)
            .or_else(|| return string_literal(value.unparenthesized()))
            .map_or_else(
                || {
                    let span = value.span();
                    return Made::Dynamic(span.start.offset, span.end.offset);
                },
                Made::Class,
            );
        collecting.record(Construction::Make {
            made,
            names: keys(parameters),
            via,
        });
    }
}

const fn literal_method<'s>(selector: &ClassLikeMemberSelector<'s>) -> Option<&'s [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn makes(selector: &ClassLikeMemberSelector<'_>) -> bool {
    return literal_method(selector).is_some_and(|method| {
        return MAKERS
            .iter()
            .any(|maker| return method.eq_ignore_ascii_case(maker));
    });
}

fn short_name(name: &[u8]) -> &[u8] {
    return name
        .rsplit(|byte| return *byte == b'\\')
        .next()
        .unwrap_or(name);
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        let constructor = method.name.value.eq_ignore_ascii_case(CONSTRUCTOR);
        collecting.parameters.push(
            method
                .parameter_list
                .parameters
                .iter()
                .filter(|_| return constructor)
                .filter(|parameter| {
                    return parameter.ampersand.is_none() && parameter.ellipsis.is_none();
                })
                .map(|parameter| return parameter.variable.name.to_vec())
                .collect(),
        );
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.parameters.pop();
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        self.enter(&class.name, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(None);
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
        anonymous: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        let made = Self::extended(anonymous, self.names);
        if made != Made::Unknown {
            let arity = anonymous
                .argument_list
                .as_ref()
                .map_or(Some(0), |arguments| {
                    let mut count = 0_usize;
                    for argument in &arguments.arguments {
                        match argument {
                            PartialArgument::Positional(positional)
                                if positional.ellipsis.is_some() =>
                            {
                                return None;
                            }
                            _ => count = count.saturating_add(1),
                        }
                    }
                    return Some(count);
                });
            collecting.record(Construction::New {
                made,
                arity,
                arguments: Arguments::Unread,
            });
        }
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_instantiation(&self, new: &'ast Instantiation<'arena>, collecting: &mut Collecting) {
        if matches!(new.class, Expression::AnonymousClass(_)) {
            return;
        }
        let made = self.made(new.class, collecting);
        let arguments = if matches!(made, Made::Dynamic(..)) {
            Arguments::Spans(spans(new.argument_list.as_ref()))
        } else {
            Arguments::Unread
        };
        collecting.record(Construction::New {
            made,
            arity: arity(new.argument_list.as_ref()),
            arguments,
        });
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let constructs = literal_method(&call.method)
            .is_some_and(|method| return method.eq_ignore_ascii_case(CONSTRUCTOR));
        if constructs && matches!(call.class, Expression::Parent(_)) {
            let construction = collecting.own().cloned().map_or_else(
                || {
                    return Construction::New {
                        made: Made::Unknown,
                        arity: arity(Some(&call.argument_list)),
                        arguments: Arguments::Unread,
                    };
                },
                |child| return forwarding(child, &call.argument_list, collecting),
            );
            collecting.record(construction);
            return;
        }
        if makes(&call.method) {
            let class = match call.class {
                Expression::Identifier(identifier) => Some(text(self.names.get(identifier))),
                Expression::Self_(_) | Expression::Static(_) => collecting.own().cloned(),
                _ => None,
            };
            let via = class.map_or_else(
                || {
                    let span = call.class.span();
                    return Via::Receiver(span.start.offset, span.end.offset);
                },
                Via::Class,
            );
            self.made_with_parameters(via, &call.argument_list, collecting);
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        if makes(&call.method) {
            let span = call.object.span();
            let via = Via::Receiver(span.start.offset, span.end.offset);
            self.made_with_parameters(via, &call.argument_list, collecting);
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        if makes(&call.method) {
            let span = call.object.span();
            let via = Via::Receiver(span.start.offset, span.end.offset);
            self.made_with_parameters(via, &call.argument_list, collecting);
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, collecting: &mut Collecting) {
        let Expression::Identifier(identifier) = call.function else {
            return;
        };
        let name = short_name(identifier.value());
        if RESOLVERS
            .iter()
            .any(|resolver| return name.eq_ignore_ascii_case(resolver))
        {
            self.made_with_parameters(Via::Function, &call.argument_list, collecting);
        }
    }
}

pub(super) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Built {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.built;
}
