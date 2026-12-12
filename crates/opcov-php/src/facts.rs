use std::borrow::Cow;
use std::collections::BTreeSet;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::assertion::Assertion;
use mago_codex::identifier::function_like::FunctionLikeIdentifier;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::mixed::TMixed;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::r#enum::TEnum;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::atomic::scalar::class_like_string::TClassLikeString;
use mago_codex::ttype::expander::{StaticClassType, TypeExpansionOptions, expand_union};
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{add_optional_union_type, get_mixed};
use mago_codex::visibility::Visibility;
use mago_span::Span;
use mago_word::{Word, ascii_lowercase_word, word};

use crate::binding::Rebinding;
use crate::eloquent::{BUILDER, Implied, MODEL, MODEL_TEMPLATE, RELATED_TEMPLATE, RELATION};
use crate::hierarchy::{Hierarchy, Scope, Scoped};
use crate::laravel::testing::Tested;
use crate::laravel::{
    Action, CONVENTIONS, ENUMERABLE, Encoding, Forwards, HANDLE, Handling, INVOKABLE, Invokable,
    Owner, VALUE_TEMPLATE, item_encoding, possible_serialisers, serialisation_chain,
    serialisation_entries,
};
use crate::narrowing::{self, Dispatching, Narrowing, slot, within};
use crate::sites::{
    Arity, By, Callable, Callee, Calling, ClassReference, Conversion, Enclosing, FirstArgument,
    Handed, Holder, Implicit, Invoked, Iteration, Link, Name, Origin, Passage, Position, Receiver,
    Site, Supplied, UNSERIALIZE as UNSERIALIZE_FUNCTION, Usage, Validating,
};
use crate::syntax::{Callback, Slot, callback, class_callback, parameter_name};
use crate::target::{Kind, Resolution};
use crate::triggers::{
    COLLECTS_RESOURCES, Invocation, Moment, Recipient, invocation, responds, returned_rules,
    validation,
};
use crate::types::{
    Classes, Dispatch, Reading, USING_CLASS, USING_PARENT, classes_in, classes_of, literal_strings,
    union_of,
};
use crate::views::Renders;

pub(crate) const NEW: &str = "new";
const VIEW_FACTORY: &str = "Illuminate\\View\\Factory";
const RENDERED_BY: &str = "make";
const CONTENT: &str = "Illuminate\\Mail\\Mailables\\Content";
const ROUTER: &str = "Illuminate\\Routing\\Router";
const ROUTE_FACADE: &str = "Illuminate\\Support\\Facades\\Route";
const CONTENT_VIEWS: [(&str, usize, &str); 4] = [
    (CONTENT, 0, "view"),
    (CONTENT, 1, "html"),
    (CONTENT, 2, "text"),
    (CONTENT, 3, "markdown"),
];
const ROUTE_VIEW: &str = "view";
const ROUTE_VIEWS: [(&str, usize, &str); 2] = [(ROUTER, 1, "view"), (ROUTE_FACADE, 1, "view")];
const CLOSURE: &str = "Closure";
const INVOKE: &str = "__invoke";
const TO_STRING: &str = "__toString";
const JSON_SERIALIZE: &str = "jsonSerialize";
const TRAVERSABLE: &str = "Traversable";
pub(crate) const CONSTRUCTOR: &str = "__construct";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Magic {
    Get,
    Set,
    Isset,
    Unset,
    Call,
    CallStatic,
}

impl Magic {
    pub(crate) const fn method(self) -> &'static str {
        return match self {
            Self::Get => "__get",
            Self::Set => "__set",
            Self::Isset => "__isset",
            Self::Unset => "__unset",
            Self::Call => "__call",
            Self::CallStatic => "__callStatic",
        };
    }

    const fn kind(self) -> Kind {
        return match self {
            Self::Get | Self::Set | Self::Isset | Self::Unset => Kind::Property,
            Self::Call | Self::CallStatic => Kind::Method,
        };
    }

    const fn writes(self) -> bool {
        return matches!(self, Self::Set | Self::Unset);
    }

    const fn of(usage: Usage) -> &'static [Self] {
        return match usage {
            Usage::Read => &[Self::Get],
            Usage::Write => &[Self::Set],
            Usage::Update => &[Self::Get, Self::Set],
            Usage::Check => &[Self::Isset],
            Usage::Probe => &[Self::Isset, Self::Get],
            Usage::Fill => &[Self::Isset, Self::Get, Self::Set],
            Usage::Remove => &[Self::Unset],
        };
    }
}

impl Magic {
    const fn offset(self) -> Option<&'static str> {
        return match self {
            Self::Get => Some(OFFSET_GET),
            Self::Set => Some(OFFSET_SET),
            Self::Isset => Some(OFFSET_EXISTS),
            Self::Unset => Some(OFFSET_UNSET),
            Self::Call | Self::CallStatic => None,
        };
    }
}

const OFFSET_GET: &str = "offsetGet";
const OFFSET_SET: &str = "offsetSet";
const OFFSET_EXISTS: &str = "offsetExists";
const OFFSET_UNSET: &str = "offsetUnset";
const GET_ITERATOR: &str = "getIterator";
const ITERATOR: &str = "Iterator";
const ITERATOR_AGGREGATE: &str = "IteratorAggregate";
const STEPS: [&str; 3] = ["rewind", "valid", "next"];
const CURRENT: &str = "current";
const KEY: &str = "key";
const COUNT: &str = "count";
const CLONE: &str = "__clone";
pub(crate) const DESTRUCTOR: &str = "__destruct";
const SERIALIZE: &str = "__serialize";
const SLEEP: &str = "__sleep";
const UNSERIALIZE: &str = "__unserialize";
const WAKEUP: &str = "__wakeup";
const SET_STATE: &str = "__set_state";
const DEBUG_INFO: &str = "__debugInfo";
const ALLOWED_CLASSES: &[u8] = b"allowed_classes";
const JSON_RESOURCE: &str = "Illuminate\\Http\\Resources\\Json\\JsonResource";
const RESOURCE_COLLECTION: &str = "Illuminate\\Http\\Resources\\Json\\ResourceCollection";
const COLLECTS_ATTRIBUTE: &str = "Illuminate\\Http\\Resources\\Attributes\\Collects";
const COLLECTS_PROPERTY: &str = "$collects";
const COLLECTION_SUFFIX: &str = "Collection";
const RESOURCE_SUFFIX: &str = "Resource";
pub(crate) const RESOURCE_COLLECTION_FACTORY: &str = "collection";
const RESOURCE_ITEM_CALLS: [&str; 4] =
    ["resolve", "resolveResourceData", "toAttributes", "toArray"];
const RESOURCE_SERIALISERS: [&str; 7] = [
    "toArray",
    "toJson",
    "toPrettyJson",
    "jsonSerialize",
    "toResponse",
    "resolve",
    "response",
];
const USES: &[u8] = b"uses";

impl Iteration {
    fn methods(self) -> Vec<&'static str> {
        let mut methods = STEPS.to_vec();
        if matches!(self, Self::Values | Self::Entries) {
            methods.push(CURRENT);
        }
        if self == Self::Entries {
            methods.push(KEY);
        }
        return methods;
    }
}

pub(crate) const IMPLIED: [&str; 9] = [
    INVOKE,
    TO_STRING,
    JSON_SERIALIZE,
    Magic::Get.method(),
    Magic::Set.method(),
    Magic::Isset.method(),
    Magic::Unset.method(),
    Magic::Call.method(),
    Magic::CallStatic.method(),
];

pub(crate) fn implied_words(method: &str) -> Vec<&'static str> {
    let named = |names: &[&str]| {
        return names
            .iter()
            .any(|name| return name.eq_ignore_ascii_case(method));
    };
    if named(&[OFFSET_GET, OFFSET_SET, OFFSET_EXISTS, OFFSET_UNSET]) {
        return Implicit::Offset(Usage::Read).words();
    }
    if named(&[GET_ITERATOR, STEPS[0], STEPS[1], STEPS[2], CURRENT, KEY]) {
        return Implicit::Iterated(Iteration::Entries).words();
    }
    if named(&[COUNT]) {
        return Implicit::Counted.words();
    }
    if named(&[CLONE]) {
        return Implicit::Cloned.words();
    }
    if named(&[DESTRUCTOR]) {
        let mut words = vec![NEW, UNSERIALIZE_FUNCTION];
        words.extend(Implicit::Cloned.words());
        return words;
    }
    if named(&[SERIALIZE, SLEEP]) {
        return Implicit::Serialized.words();
    }
    if named(&[UNSERIALIZE, WAKEUP]) {
        return vec![UNSERIALIZE_FUNCTION];
    }
    if named(&[SET_STATE]) {
        return Implicit::Exported.words();
    }
    if named(&[DEBUG_INFO]) {
        return Implicit::Dumped.words();
    }
    return Vec::new();
}

pub(crate) fn real_method(
    codebase: &CodebaseMetadata,
    class: &str,
    member: &str,
) -> Option<(String, Visibility)> {
    let declaring = codebase.get_declaring_method_class(class.as_bytes(), member.as_bytes())?;
    let lowered = ascii_lowercase_word(member.as_bytes());
    let pseudo = codebase
        .get_class_like(declaring.as_bytes())
        .is_some_and(|metadata| {
            return metadata.pseudo_methods.contains(&lowered)
                || metadata.static_pseudo_methods.contains(&lowered);
        });
    if pseudo {
        return None;
    }
    return codebase
        .get_method(declaring.as_bytes(), member.as_bytes())
        .filter(|method| return !method.flags.is_magic_method())
        .and_then(|method| return method.method_metadata.as_ref())
        .map(|method| return (declaring.to_string(), method.visibility));
}

pub(crate) fn case_value(codebase: &CodebaseMetadata, class: &str, case: &str) -> Option<String> {
    let value = codebase
        .get_enum_case(class.as_bytes(), case.as_bytes())?
        .value_type
        .clone()?;
    return literal_strings(&TUnion::from_atomic(value))
        .into_iter()
        .next();
}

pub(crate) fn serves(
    hierarchy: Hierarchy<'_>,
    magic: Magic,
    class: &str,
    member: &str,
    scope: Scope<'_>,
) -> bool {
    let codebase = hierarchy.codebase();
    if magic.kind() == Kind::Method {
        return real_method(codebase, class, member).is_some_and(|(declaring, visibility)| {
            let audience =
                hierarchy.audience_of(Kind::Method, class, member, visibility, declaring);
            return hierarchy.sees(scope, &audience);
        });
    }
    let property = format!("${member}");
    let Some(declaring) =
        codebase.get_declaring_property_class(class.as_bytes(), property.as_bytes())
    else {
        return false;
    };
    return codebase
        .get_declaring_property(class.as_bytes(), property.as_bytes())
        .is_some_and(|declared| {
            let visibility = if magic.writes() {
                declared.write_visibility
            } else {
                declared.read_visibility
            };
            let audience = hierarchy.audience_of(
                Kind::Property,
                class,
                member,
                visibility,
                declaring.to_string(),
            );
            return hierarchy.sees(scope, &audience);
        });
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Acceptance {
    Callable,
    Unknown,
    Other,
}

fn certainty(acceptances: impl Iterator<Item = Acceptance>, open: bool) -> Option<Resolution> {
    let mut unknown = open;
    for acceptance in acceptances {
        match acceptance {
            Acceptance::Callable => return Some(Resolution::Typed),
            Acceptance::Unknown => unknown = true,
            Acceptance::Other => {}
        }
    }
    return unknown.then_some(Resolution::ByName);
}

fn declared(type_union: Option<&TUnion>) -> Acceptance {
    return match type_union {
        None => Acceptance::Unknown,
        Some(union) if takes_callable(union) => Acceptance::Callable,
        Some(_) => Acceptance::Other,
    };
}

fn takes_callable(union: &TUnion) -> bool {
    return union.types.iter().any(callable_atomic);
}

fn pair_elements(array: &TArray) -> Option<(&TUnion, &TUnion)> {
    return match array {
        TArray::List(list) => {
            let known = list.known_elements.as_ref()?;
            Some((&known.get(&0)?.1, &known.get(&1)?.1))
        }
        TArray::Keyed(keyed) => {
            let known = keyed.known_items.as_ref()?;
            Some((
                &known.get(&ArrayKey::Integer(0))?.1,
                &known.get(&ArrayKey::Integer(1))?.1,
            ))
        }
    };
}

fn callable_atomic(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Callable(_) => true,
        TAtomic::Object(TObject::Named(named)) => named
            .name
            .as_bytes()
            .eq_ignore_ascii_case(CLOSURE.as_bytes()),
        TAtomic::Object(TObject::HasMethod(method)) => method.has_method(INVOKE.as_bytes()),
        TAtomic::Scalar(TScalar::String(string)) => string.is_callable,
        TAtomic::Array(array) => pair_elements(array).is_some_and(|(holder, method)| {
            return holder.types.iter().any(|atomic| {
                return matches!(
                    atomic,
                    TAtomic::Object(_) | TAtomic::Scalar(TScalar::ClassLikeString(_))
                );
            }) && method
                .types
                .iter()
                .any(|atomic| return matches!(atomic, TAtomic::Scalar(TScalar::String(_))));
        }),
        TAtomic::GenericParameter(parameter) => takes_callable(&parameter.constraint),
        _ => false,
    };
}

const fn callable_source(atomic: &TAtomic) -> Option<FunctionLikeIdentifier> {
    return match atomic {
        TAtomic::Callable(TCallable::Alias(source)) => Some(*source),
        TAtomic::Callable(TCallable::Signature(signature)) => signature.source,
        _ => None,
    };
}

fn literal_text(atomic: &TAtomic) -> Option<String> {
    return match atomic {
        TAtomic::Scalar(TScalar::ClassLikeString(TClassLikeString::Literal { value })) => {
            Some(value.to_string())
        }
        TAtomic::Scalar(TScalar::String(string)) => string
            .get_known_literal_value()
            .map(|value| return String::from_utf8_lossy(value).into_owned()),
        _ => None,
    };
}

fn may_be_text(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Scalar(
            TScalar::String(_) | TScalar::ClassLikeString(_) | TScalar::Generic | TScalar::ArrayKey,
        )
        | TAtomic::Mixed(_)
        | TAtomic::Placeholder
        | TAtomic::Variable(_) => true,
        TAtomic::GenericParameter(parameter) => parameter.constraint.types.iter().any(may_be_text),
        _ => false,
    };
}

fn parameter<'f>(
    function: &'f FunctionLikeMetadata,
    slot: &Slot,
) -> Option<&'f FunctionLikeParameterMetadata> {
    return function
        .parameters
        .iter()
        .enumerate()
        .find(|(position, parameter)| {
            return slot.binds(
                *position,
                &parameter_name(parameter.name.0.as_bytes()),
                parameter.flags.is_variadic(),
            );
        })
        .map(|(_, parameter)| return parameter);
}

fn named_parameter<'f>(
    function: &'f FunctionLikeMetadata,
    name: &str,
) -> Option<&'f FunctionLikeParameterMetadata> {
    let wanted = parameter_name(name.as_bytes());
    return function
        .parameters
        .iter()
        .find(|parameter| return parameter_name(parameter.name.0.as_bytes()) == wanted);
}

fn takes_text(union: &TUnion) -> bool {
    return union
        .types
        .iter()
        .any(|atomic| return matches!(atomic, TAtomic::Scalar(TScalar::String(_))));
}

fn accepts(function: &FunctionLikeMetadata, slot: &Slot) -> Option<Acceptance> {
    let parameter = parameter(function, slot)?;
    let asserted = function
        .if_true_assertions
        .get(&parameter.name.0)
        .is_some_and(|assertions| {
            return assertions.iter().any(|assertion| {
                return matches!(assertion, Assertion::IsType(atomic) if callable_atomic(atomic));
            });
        });
    if asserted {
        return Some(Acceptance::Callable);
    }
    return Some(declared(
        parameter
            .type_metadata
            .as_ref()
            .map(|metadata| return &metadata.type_union),
    ));
}

pub(crate) fn flattened_atomics(union: &TUnion, found: &mut Vec<TAtomic>) {
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Array(TArray::List(list)) => {
                flattened_atomics(&list.element_type, found);
                for (_, element) in list
                    .known_elements
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    flattened_atomics(element, found);
                }
            }
            TAtomic::Array(TArray::Keyed(keyed)) => {
                if let Some((_, value)) = &keyed.parameters {
                    flattened_atomics(value, found);
                }
                for (_, item) in keyed
                    .known_items
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    flattened_atomics(item, found);
                }
            }
            other => found.push(other.clone()),
        }
    }
}

enum Members {
    Named(Vec<String>),
    Any,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Supply {
    pub(crate) arity: Option<usize>,
    pub(crate) objects: Vec<Option<Vec<String>>>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Reference {
    Function {
        candidates: Vec<String>,
        names: Vec<String>,
        objects: Vec<String>,
    },
    Constant {
        candidates: Vec<String>,
    },
    Method {
        member: String,
        receivers: Classes,
        query: Classes,
        through_this: bool,
        names: Vec<String>,
        objects: Vec<String>,
        dispatch: Dispatch,
    },
    Static {
        member: String,
        receivers: Classes,
        runs_as: Classes,
        dispatch: Dispatch,
        names: Vec<String>,
        objects: Vec<String>,
    },
    New {
        classes: Classes,
        dispatch: Dispatch,
        supply: Option<Supply>,
        prefix: Option<String>,
    },
    ClassConstant {
        member: String,
        classes: Classes,
        dispatch: Dispatch,
    },
    Property {
        member: String,
        receivers: Classes,
        dispatch: Dispatch,
    },
    Any {
        kind: Kind,
        receivers: Classes,
        dispatch: Dispatch,
    },
    Magic {
        magic: Magic,
        member: Option<String>,
        receivers: Classes,
        dispatch: Dispatch,
    },
    Passed {
        member: String,
        receivers: Classes,
        calling: Calling,
        arguments: Vec<Passed>,
        arity: Arity,
        within: Option<String>,
        origin: Option<Classes>,
    },
    Handed {
        moment: Moment,
        classes: Classes,
    },
    Responded(Box<Self>),
    Ruled {
        names: Vec<String>,
    },
    Eloquent(Implied),
    Tested(Tested),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Passed {
    pub(crate) strings: Vec<String>,
    pub(crate) classes: Classes,
    pub(crate) first: Classes,
    pub(crate) each: Classes,
    pub(crate) value: Option<TUnion>,
    pub(crate) items: Option<TUnion>,
}

impl Passed {
    fn for_copy(&self, user: &str, parent: Option<&str>) -> Self {
        return Self {
            strings: self.strings.clone(),
            classes: self.classes.for_copy(user, parent),
            first: self.first.for_copy(user, parent),
            each: self.each.for_copy(user, parent),
            value: self.value.clone(),
            items: self.items.clone(),
        };
    }
}

fn array_items(array: &TArray) -> (Option<&TUnion>, Vec<&TUnion>) {
    return match array {
        TArray::List(list) => {
            let known = list.known_elements.as_ref();
            let first = known
                .and_then(|known| return known.get(&0))
                .map(|(_, element)| return element)
                .or(Some(&list.element_type));
            let mut items: Vec<&TUnion> = known
                .into_iter()
                .flat_map(|known| return known.values())
                .map(|(_, element)| return element)
                .collect();
            items.push(&list.element_type);
            (first, items)
        }
        TArray::Keyed(keyed) => {
            let known = keyed.known_items.as_ref();
            let first = known
                .and_then(|known| return known.get(&ArrayKey::Integer(0)))
                .map(|(_, item)| return item)
                .or_else(|| return keyed.parameters.as_ref().map(|(_, value)| return &**value));
            let mut items: Vec<&TUnion> = known
                .into_iter()
                .flat_map(|known| return known.values())
                .map(|(_, item)| return item)
                .collect();
            items.extend(keyed.parameters.as_ref().map(|(_, value)| return &**value));
            (first, items)
        }
    };
}

pub(crate) fn short_name(name: &str) -> &str {
    return name.rsplit('\\').next().unwrap_or(name);
}

impl Reference {
    fn lookup_names(&self) -> Vec<String> {
        return match self {
            Self::Function { candidates, .. } | Self::Constant { candidates } => candidates
                .iter()
                .map(|candidate| return short_name(candidate).to_ascii_lowercase())
                .collect(),
            Self::Method { member, .. }
            | Self::Static { member, .. }
            | Self::ClassConstant { member, .. }
            | Self::Property { member, .. }
            | Self::Passed { member, .. } => vec![member.to_ascii_lowercase()],
            Self::New { .. } => vec![NEW.to_owned()],
            Self::Magic { magic, .. } => vec![magic.method().to_ascii_lowercase()],
            Self::Ruled { names } => names.clone(),
            Self::Handed { moment, classes } => moment
                .words()
                .iter()
                .map(|word| return word.to_ascii_lowercase())
                .chain(
                    classes
                        .known()
                        .iter()
                        .map(|class| return short_name(class).to_ascii_lowercase()),
                )
                .collect(),
            Self::Responded(reference) => Moment::Responded
                .words()
                .iter()
                .map(|word| return word.to_ascii_lowercase())
                .chain(reference.lookup_names())
                .collect(),
            Self::Eloquent(implied) => implied.lookup_names(),
            Self::Tested(tested) => vec![tested.lookup_name()],
            Self::Any { .. } => Vec::new(),
        };
    }

    pub(crate) fn receivers_unknown(&self) -> bool {
        return match self {
            Self::Method { receivers, .. } => receivers.known().is_empty(),
            Self::Handed { classes, .. } => classes.known().is_empty(),
            Self::Eloquent(Implied::Serialized { models }) => models.known().is_empty(),
            _ => false,
        };
    }

    const fn names_any(&self) -> bool {
        return matches!(self, Self::Any { .. });
    }
}

impl Reference {
    pub(crate) fn narrowed(&self, classes: &[String]) -> Option<Self> {
        let Self::Method {
            member,
            query,
            through_this,
            names,
            objects,
            dispatch,
            ..
        } = self
        else {
            return None;
        };
        return Some(Self::Method {
            member: member.clone(),
            receivers: Classes::Known(classes.to_vec()),
            query: query.clone(),
            through_this: *through_this,
            names: names.clone(),
            objects: objects.clone(),
            dispatch: *dispatch,
        });
    }

    pub(crate) fn for_copy(&self, user: &str, parent: Option<&str>) -> Self {
        let copy = |classes: &mut Classes| *classes = classes.for_copy(user, parent);
        let mut copied = self.clone();
        match &mut copied {
            Self::Function { .. } | Self::Constant { .. } | Self::Ruled { .. } => {}
            Self::Method {
                receivers, query, ..
            } => {
                copy(receivers);
                copy(query);
            }
            Self::Static {
                receivers, runs_as, ..
            } => {
                copy(receivers);
                copy(runs_as);
            }
            Self::Property { receivers, .. }
            | Self::Any { receivers, .. }
            | Self::Magic { receivers, .. } => copy(receivers),
            Self::New { classes, .. }
            | Self::ClassConstant { classes, .. }
            | Self::Handed { classes, .. } => copy(classes),
            Self::Passed {
                receivers,
                arguments,
                origin,
                ..
            } => {
                copy(receivers);
                for argument in arguments.iter_mut() {
                    *argument = argument.for_copy(user, parent);
                }
                if let Some(origin) = origin {
                    copy(origin);
                }
            }
            Self::Responded(reference) => **reference = reference.for_copy(user, parent),
            Self::Eloquent(implied) => *implied = implied.for_copy(user, parent),
            Self::Tested(tested) => *tested = tested.for_copy(user, parent),
        }
        return copied;
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct TraitCopy {
    pub(crate) user: String,
    pub(crate) parent: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Resolved {
    pub(crate) line: u32,
    pub(crate) scope: Option<usize>,
    pub(crate) copies: Option<usize>,
    pub(crate) reference: Reference,
    pub(crate) certainty: Resolution,
    pub(crate) routed: Option<Action>,
    pub(crate) dispatching: Dispatching,
    pub(crate) key: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub(crate) struct Sited {
    pub(crate) resolved: Vec<Resolved>,
    pub(crate) scopes: Vec<Scoped>,
    pub(crate) copies: Vec<Vec<TraitCopy>>,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub(crate) struct FileFacts {
    sited: Sited,
    pub(crate) names: BTreeSet<String>,
    names_any: bool,
    pub(crate) untyped: Option<String>,
    pub(crate) renders: Renders,
}

impl FileFacts {
    pub(crate) fn new(sited: Sited, untyped: Option<String>, renders: Renders) -> Self {
        let names = sited
            .resolved
            .iter()
            .flat_map(|entry| return entry.reference.lookup_names())
            .collect();
        let names_any = sited
            .resolved
            .iter()
            .any(|entry| return entry.reference.names_any());
        return Self {
            sited,
            names,
            names_any,
            untyped,
            renders,
        };
    }

    pub(crate) fn scope_of(&self, entry: &Resolved) -> Scope<'_> {
        return Scope::stored(
            entry
                .scope
                .and_then(|index| return self.sited.scopes.get(index)),
        );
    }

    pub(crate) fn scoped(&self, index: usize) -> Option<&Scoped> {
        return self.sited.scopes.get(index);
    }

    pub(crate) fn copies_of(&self, entry: &Resolved) -> Option<&[TraitCopy]> {
        return entry
            .copies
            .and_then(|index| return self.sited.copies.get(index))
            .map(Vec::as_slice);
    }

    pub(crate) fn mentions(&self, needles: &BTreeSet<String>) -> bool {
        return self.names_any && !needles.is_empty()
            || needles
                .iter()
                .any(|needle| return self.names.contains(needle));
    }

    pub(crate) fn named<'f>(
        &'f self,
        needles: &'f BTreeSet<String>,
    ) -> impl Iterator<Item = &'f Resolved> {
        return self.sited.resolved.iter().filter(|entry| {
            return entry.reference.names_any()
                || entry
                    .reference
                    .lookup_names()
                    .iter()
                    .any(|name| return needles.contains(name));
        });
    }
}

fn declared_property_type(
    codebase: &CodebaseMetadata,
    object: &TObject,
    class: Word,
    property: Word,
) -> Option<TUnion> {
    let (class, name) = (class.as_bytes(), property.as_bytes());
    let (declaring, declared) = codebase
        .get_declaring_property_class(class, name)
        .zip(codebase.get_declaring_property(class, name))
        .or_else(|| {
            let declaring = *codebase
                .get_class_like(class)?
                .magic_property_ids
                .get(&property)?;
            return Some((
                declaring,
                codebase.get_declaring_magic_property(class, name)?,
            ));
        })?;
    let mut declared = declared.type_metadata.as_ref()?.type_union.clone();
    expand_union(
        codebase,
        &mut declared,
        &TypeExpansionOptions {
            self_class: Some(declaring),
            static_class_type: StaticClassType::Object(object.clone()),
            ..TypeExpansionOptions::default()
        },
    );
    return Some(declared);
}

fn read_property(
    codebase: &CodebaseMetadata,
    owner: &TAtomic,
    property: Word,
    read: &mut Option<TUnion>,
) {
    let declared = match owner {
        TAtomic::Null => return,
        TAtomic::GenericParameter(parameter) => {
            for constraint in parameter.constraint.types.iter() {
                read_property(codebase, constraint, property, read);
            }
            return;
        }
        TAtomic::Object(object @ TObject::Named(named)) => {
            declared_property_type(codebase, object, named.name, property)
        }
        _ => None,
    };
    let declared = declared.unwrap_or_else(get_mixed);
    *read = Some(add_optional_union_type(declared, read.as_ref(), codebase));
}

const fn late_bound(receiver: &Receiver) -> bool {
    return matches!(receiver.link, Link::This);
}

fn rooted_at_this(receiver: &Receiver) -> bool {
    return match &receiver.link {
        Link::This => true,
        Link::Property { object, .. } => rooted_at_this(object),
        Link::Element { .. } | Link::Offset { .. } | Link::Other => false,
    };
}

pub(crate) struct Resolver<'a> {
    pub(crate) hierarchy: Hierarchy<'a>,
    pub(crate) artifacts: Option<&'a AnalysisArtifacts>,
    pub(crate) this: Option<&'a str>,
    pub(crate) forwards: &'a Forwards,
    pub(crate) users: &'a [TraitCopy],
    pub(crate) rebinding: Rebinding<'a>,
    pub(crate) narrowing: &'a Narrowing,
}

impl Resolver<'_> {
    pub(crate) fn type_of(&self, span: &Span) -> Option<&TUnion> {
        return self.artifacts?.get_expression_type(span);
    }

    fn iterated_value(&self, named: &TNamedObject) -> Option<TUnion> {
        let value = self
            .hierarchy
            .codebase()
            .get_class_like(TRAVERSABLE.as_bytes())?
            .template_types
            .get_index(1)
            .map(|(name, _)| return name.to_string())?;
        return self.template_argument(
            &named.name.to_string(),
            named.get_type_parameters(),
            TRAVERSABLE,
            &value,
        );
    }

    fn offset_type(&self, container: &Receiver) -> Option<TUnion> {
        let held = self.receiver_type(container)?;
        let codebase = self.hierarchy.codebase();
        let mut offsets = None;
        for atomic in held.types.iter() {
            let offset = match atomic {
                TAtomic::Array(array) => joined(array_items(array).1, codebase),
                TAtomic::Object(TObject::Named(named)) => self
                    .declared_method(&named.name.to_string(), OFFSET_GET)
                    .and_then(|method| return method.return_type_metadata.as_ref())
                    .map(|returned| return returned.type_union.clone()),
                _ => None,
            };
            offsets = Some(add_optional_union_type(
                offset.unwrap_or_else(get_mixed),
                offsets.as_ref(),
                codebase,
            ));
        }
        return offsets;
    }

    fn element_type(&self, iterable: &Receiver) -> Option<TUnion> {
        let iterated = self.receiver_type(iterable)?;
        let mut elements = None;
        for atomic in iterated.types.iter() {
            let element = match atomic {
                TAtomic::Array(array) => joined(array_items(array).1, self.hierarchy.codebase()),
                TAtomic::Object(TObject::Named(named)) => self.iterated_value(named),
                _ => Some(get_mixed()),
            };
            let element = element.unwrap_or_else(get_mixed);
            elements = Some(add_optional_union_type(
                element,
                elements.as_ref(),
                self.hierarchy.codebase(),
            ));
        }
        return elements;
    }

    pub(crate) fn receiver_type(&self, receiver: &Receiver) -> Option<Cow<'_, TUnion>> {
        match &receiver.link {
            Link::Element { iterable } => return self.element_type(iterable).map(Cow::Owned),
            Link::Offset { container } => return self.offset_type(container).map(Cow::Owned),
            Link::This | Link::Property { .. } | Link::Other => {}
        }
        let recorded = match self.rebinding {
            Rebinding::Rebound { .. } if rooted_at_this(receiver) => None,
            Rebinding::Lexical | Rebinding::Rebound { .. } => self.type_of(&receiver.span),
        };
        if let Some(recorded) = recorded {
            return Some(Cow::Borrowed(recorded));
        }
        return match &receiver.link {
            Link::This => {
                let object = TNamedObject::new_this(word(self.this?.as_bytes()));
                Some(Cow::Owned(TUnion::from_atomic(TAtomic::Object(
                    TObject::Named(object),
                ))))
            }
            Link::Property { object, member } => {
                let owner = self.receiver_type(object)?;
                let property = word(format!("${member}").as_bytes());
                let mut read = None;
                for atomic in owner.types.iter() {
                    read_property(self.hierarchy.codebase(), atomic, property, &mut read);
                }
                read.map(Cow::Owned)
            }
            Link::Element { .. } | Link::Offset { .. } | Link::Other => None,
        };
    }

    fn held_slot(&self, receiver: &Receiver) -> Option<narrowing::Slot> {
        let lexical = self
            .this
            .filter(|_| return self.users.is_empty() && self.rebinding == Rebinding::Lexical)?;
        return slot(
            self.hierarchy.codebase(),
            lexical,
            receiver.held_property()?,
        );
    }

    pub(crate) fn dispatching(&self, site: &Site) -> Dispatching {
        let Some(receiver) = site.method_receiver() else {
            return Dispatching::default();
        };
        return Dispatching {
            held: self.held_slot(receiver),
            state: self.narrowing.state(receiver.span).cloned(),
        };
    }

    fn method_receivers(&self, receiver: &Receiver) -> (Classes, Dispatch) {
        return self
            .held_slot(receiver)
            .and_then(|held| return self.narrowing.exact(&held))
            .map_or_else(
                || return (self.objects(receiver), Dispatch::Late),
                |class| return (Classes::Known(vec![class.to_owned()]), Dispatch::Exact),
            );
    }

    pub(crate) fn objects(&self, receiver: &Receiver) -> Classes {
        if let Some(narrowed) = self.narrowing.receiver(receiver.span) {
            return Classes::Known(narrowed.to_vec());
        }
        let classes = self
            .receiver_type(receiver)
            .map_or(Classes::unknown(), |union| {
                return classes_of(&union, self.this, Reading::Objects);
            });
        let Some(supplied) = self.narrowing.supplied(receiver.span) else {
            return classes;
        };
        return within(self.hierarchy, &classes, supplied);
    }

    const fn own(&self) -> Option<&str> {
        return match self.rebinding {
            Rebinding::Lexical => self.this,
            Rebinding::Rebound { scope } => scope.class(),
        };
    }

    const fn seeing(&self) -> Scope<'_> {
        return match self.rebinding {
            Rebinding::Lexical => Scope::of(self.this),
            Rebinding::Rebound { scope } => scope,
        };
    }

    fn users_parent(&self) -> Classes {
        if self.this == Some(USING_CLASS) {
            return Classes::Known(vec![USING_PARENT.to_owned()]);
        }
        let codebase = self.hierarchy.codebase();
        let parent = self
            .this
            .and_then(|user| return codebase.get_class_like(user.as_bytes()))
            .and_then(|user| return user.direct_parent_class)
            .and_then(|parent| return codebase.get_class_like(parent.as_bytes()));
        return parent.map_or(Classes::unknown(), |parent| {
            return Classes::Known(vec![parent.original_name.to_string()]);
        });
    }

    fn runs_as(&self, reference: &ClassReference) -> Classes {
        return match reference {
            ClassReference::Own
            | ClassReference::Late
            | ClassReference::Parent(_)
            | ClassReference::UsersParent => self.this.map_or_else(
                || return self.classes(reference),
                |class| return Classes::Known(vec![class.to_owned()]),
            ),
            ClassReference::Named(_) | ClassReference::Expression { .. } => self.classes(reference),
        };
    }

    pub(crate) fn classes(&self, reference: &ClassReference) -> Classes {
        return match reference {
            ClassReference::Named(name) => Classes::Known(vec![name.clone()]),
            ClassReference::Own => self.own().map_or(Classes::unknown(), |class| {
                return Classes::Known(vec![class.to_owned()]);
            }),
            ClassReference::Late => self.this.map_or(Classes::unknown(), |class| {
                return Classes::Known(vec![class.to_owned()]);
            }),
            ClassReference::Parent(parent) => {
                let parent = match self.rebinding {
                    Rebinding::Lexical => parent.clone(),
                    Rebinding::Rebound {
                        scope: Scope::Derived(base),
                    } => Some(base.to_owned()),
                    Rebinding::Rebound { scope } => scope
                        .class()
                        .and_then(|scope| {
                            return self.hierarchy.codebase().get_class_like(scope.as_bytes());
                        })
                        .and_then(|scope| return scope.direct_parent_class)
                        .and_then(|parent| {
                            return self.hierarchy.codebase().get_class_like(parent.as_bytes());
                        })
                        .map(|parent| return parent.original_name.to_string()),
                };
                parent.map_or(Classes::unknown(), |parent| {
                    return Classes::Known(vec![parent]);
                })
            }
            ClassReference::UsersParent => self.users_parent(),
            ClassReference::Expression { span, .. } => {
                self.type_of(span).map_or(Classes::unknown(), |union| {
                    return classes_of(union, self.this, Reading::ClassNames);
                })
            }
        };
    }

    fn dispatched(&self, argument: Option<&FirstArgument>) -> Vec<String> {
        return argument
            .and_then(|argument| return self.type_of(&argument.span))
            .map_or_else(Vec::new, |union| {
                return classes_of(union, self.this, Reading::Objects)
                    .known()
                    .to_vec();
            });
    }

    pub(crate) fn names(&self, argument: Option<&FirstArgument>) -> Vec<String> {
        let Some(argument) = argument else {
            return Vec::new();
        };
        let mut names = self
            .type_of(&argument.span)
            .map_or_else(Vec::new, literal_strings);
        names.extend(argument.literal.clone());
        names.sort();
        names.dedup();
        return names;
    }

    fn passed(&self, span: &Span) -> Passed {
        let Some(union) = self.type_of(span) else {
            return Passed {
                strings: Vec::new(),
                classes: Classes::unknown(),
                first: Classes::unknown(),
                each: Classes::unknown(),
                value: None,
                items: None,
            };
        };
        let mut strings = literal_strings(union);
        let mut first: Vec<TAtomic> = Vec::new();
        let mut each: Vec<TAtomic> = Vec::new();
        for atomic in union.types.iter() {
            match atomic {
                TAtomic::Array(array) => {
                    let (head, items) = array_items(array);
                    first.extend(
                        head.into_iter()
                            .flat_map(|head| return head.types.iter().cloned()),
                    );
                    for item in items {
                        strings.extend(literal_strings(item));
                        each.extend(item.types.iter().cloned());
                    }
                }
                TAtomic::Object(TObject::Enum(TEnum {
                    name,
                    case: Some(case),
                })) => {
                    strings.extend(case_value(
                        self.hierarchy.codebase(),
                        &name.to_string(),
                        &case.to_string(),
                    ));
                    each.push(atomic.clone());
                }
                TAtomic::Object(TObject::Named(named))
                    if self.hierarchy.is(&named.name.to_string(), TRAVERSABLE) =>
                {
                    match named.get_type_parameters().and_then(<[TUnion]>::last) {
                        Some(element) => each.extend(element.types.iter().cloned()),
                        None => each.push(TAtomic::Mixed(TMixed::new())),
                    }
                }
                other => each.push(other.clone()),
            }
        }
        strings.sort();
        strings.dedup();
        return Passed {
            strings,
            classes: classes_of(union, self.this, Reading::ClassNames),
            first: classes_in(&first, self.this, Reading::ClassNames),
            each: classes_in(&each, self.this, Reading::ClassNames),
            value: Some(union.clone()),
            items: union_of(each),
        };
    }

    fn passing(&self, passage: &Passage) -> Vec<Reference> {
        let (member, receivers, calling) = match &passage.callee {
            Callee::Method {
                receiver,
                member: Name::Literal(member),
            } => (member.as_str(), self.objects(receiver), Calling::Object),
            Callee::Static {
                class,
                member: Name::Literal(member),
                ..
            } => (member.as_str(), self.classes(class), Calling::Class),
            Callee::New(class) => (CONSTRUCTOR, self.classes(class), Calling::Class),
            Callee::Method { .. } | Callee::Static { .. } | Callee::Function(_) => {
                return Vec::new();
            }
        };
        let origin = passage.origin.as_ref().map(|origin| {
            return match origin {
                Origin::Argument(span) => self.passed(span).classes,
                Origin::Class(class) => self.classes(class),
            };
        });
        return vec![Reference::Passed {
            member: member.to_owned(),
            receivers,
            calling,
            origin,
            arguments: passage
                .arguments
                .iter()
                .map(|span| return self.passed(span))
                .collect(),
            arity: passage.arity,
            within: passage.within.clone(),
        }];
    }

    pub(crate) fn template_argument(
        &self,
        class: &str,
        parameters: Option<&[TUnion]>,
        ancestor: &str,
        template: &str,
    ) -> Option<TUnion> {
        if !self.hierarchy.is(class, ancestor) {
            return None;
        }
        let metadata = self.hierarchy.codebase().get_class_like(class.as_bytes())?;
        let own = |name: &str| {
            return metadata
                .template_types
                .get_index_of(&word(name.as_bytes()))
                .and_then(|position| return parameters?.get(position).cloned());
        };
        if let Some(bound) = own(template) {
            return Some(bound);
        }
        let resolved = metadata
            .template_extended_parameters
            .get(&ascii_lowercase_word(ancestor.as_bytes()))?
            .get(&word(template.as_bytes()))?;
        let forwarded = resolved.types.iter().find_map(|atomic| {
            return match atomic {
                TAtomic::GenericParameter(parameter) => own(&parameter.parameter_name.to_string()),
                _ => None,
            };
        });
        return Some(forwarded.unwrap_or_else(|| return resolved.clone()));
    }

    fn query_models(&self, receiver: &Receiver) -> Classes {
        let Some(union) = self.receiver_type(receiver) else {
            return Classes::unknown();
        };
        let mut open = classes_of(&union, self.this, Reading::Objects).is_open();
        let mut models = Vec::new();
        for atomic in union.types.iter() {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                continue;
            };
            for (ancestor, template) in [(BUILDER, MODEL_TEMPLATE), (RELATION, RELATED_TEMPLATE)] {
                let Some(bound) = self.template_argument(
                    &named.name.to_string(),
                    named.get_type_parameters(),
                    ancestor,
                    template,
                ) else {
                    continue;
                };
                let queried = classes_of(&bound, self.this, Reading::Objects);
                let concrete: Vec<String> = queried
                    .known()
                    .iter()
                    .filter(|name| return !name.eq_ignore_ascii_case(MODEL))
                    .cloned()
                    .collect();
                open |= queried.is_open() || concrete.is_empty();
                models.extend(concrete);
            }
        }
        models.sort();
        models.dedup();
        if open {
            return Classes::Open(models);
        }
        return Classes::Known(models);
    }

    fn members(&self, name: &Name) -> Members {
        let span = match name {
            Name::Literal(member) => return Members::Named(vec![member.clone()]),
            Name::Dynamic(span) => span,
        };
        let Some(union) = self.type_of(span) else {
            return Members::Any;
        };
        let mut named = Vec::with_capacity(union.types.len());
        for atomic in union.types.iter() {
            if let Some(text) = literal_text(atomic) {
                named.push(text);
            } else if may_be_text(atomic) {
                return Members::Any;
            }
        }
        named.sort();
        named.dedup();
        return Members::Named(named);
    }

    fn holders(&self, receiver: &Receiver) -> Classes {
        return self
            .receiver_type(receiver)
            .map_or(Classes::unknown(), |union| {
                return classes_of(&union, self.this, Reading::ClassNames);
            });
    }

    fn forwarded(&self, classes: &Classes) -> Classes {
        let mut all = classes.known().to_vec();
        for class in classes.known() {
            all.extend(
                self.forwards
                    .get(&class.to_ascii_lowercase())
                    .into_iter()
                    .flatten()
                    .cloned(),
            );
        }
        all.sort();
        all.dedup();
        return classes.with(all);
    }

    fn magic(
        &self,
        magic: Magic,
        member: Option<&str>,
        receivers: &Classes,
        dispatch: Dispatch,
    ) -> Option<Reference> {
        let unserved: Vec<String> = receivers
            .known()
            .iter()
            .filter(|class| {
                return member.is_none_or(|member| {
                    return !serves(self.hierarchy, magic, class, member, self.seeing());
                });
            })
            .cloned()
            .collect();
        if unserved.is_empty() && !receivers.is_open() {
            return None;
        }
        return Some(Reference::Magic {
            magic,
            member: member.map(str::to_owned),
            receivers: receivers.with(unserved),
            dispatch,
        });
    }

    fn instance_calls(
        &self,
        receiver: &Receiver,
        member: &Name,
        names: &[String],
        objects: &[String],
    ) -> Vec<Reference> {
        let receivers = self.objects(receiver);
        let Members::Named(members) = self.members(member) else {
            return std::iter::once(Reference::Any {
                kind: Kind::Method,
                receivers: receivers.clone(),
                dispatch: Dispatch::Late,
            })
            .chain(self.magic(Magic::Call, None, &receivers, Dispatch::Late))
            .collect();
        };
        let query = self.query_models(receiver);
        let (called, dispatch) = self.method_receivers(receiver);
        let mut found = Vec::with_capacity(members.len().saturating_mul(2));
        for member in members {
            found.extend(self.magic(Magic::Call, Some(&member), &receivers, Dispatch::Late));
            found.push(Reference::Method {
                member,
                receivers: called.clone(),
                query: query.clone(),
                through_this: late_bound(receiver),
                names: names.to_vec(),
                objects: objects.to_vec(),
                dispatch,
            });
        }
        return found;
    }

    fn class_magic(&self, class: &ClassReference, receivers: &Classes, calling: Calling) -> Magic {
        if calling == Calling::Class {
            return Magic::CallStatic;
        }
        let instance = class.is_relative()
            || self.this.is_some_and(|this| {
                return receivers
                    .known()
                    .iter()
                    .any(|class| return self.hierarchy.is(this, class));
            });
        return if instance {
            Magic::Call
        } else {
            Magic::CallStatic
        };
    }

    fn static_calls(
        &self,
        class: &ClassReference,
        member: &Name,
        calling: Calling,
        names: &[String],
        objects: &[String],
    ) -> Vec<Reference> {
        let receivers = self.classes(class);
        let runs_as = self.runs_as(class);
        let dispatch = class.dispatch();
        let magic = self.class_magic(class, &receivers, calling);
        let Members::Named(members) = self.members(member) else {
            return std::iter::once(Reference::Any {
                kind: Kind::Method,
                receivers: receivers.clone(),
                dispatch,
            })
            .chain(self.magic(magic, None, &receivers, dispatch))
            .collect();
        };
        let mut found = Vec::with_capacity(members.len().saturating_mul(2));
        for member in members {
            found.extend(self.magic(magic, Some(&member), &receivers, dispatch));
            found.push(Reference::Static {
                member,
                receivers: receivers.clone(),
                runs_as: runs_as.clone(),
                dispatch,
                names: names.to_vec(),
                objects: objects.to_vec(),
            });
        }
        return found;
    }

    fn named_members(
        &self,
        member: &Name,
        kind: Kind,
        receivers: &Classes,
        dispatch: Dispatch,
        reference: impl Fn(String) -> Reference,
    ) -> Vec<Reference> {
        return match self.members(member) {
            Members::Named(members) => members.into_iter().map(reference).collect(),
            Members::Any => vec![Reference::Any {
                kind,
                receivers: receivers.clone(),
                dispatch,
            }],
        };
    }

    fn property(&self, receiver: &Receiver, member: &Name, usage: Usage) -> Vec<Reference> {
        let receivers = self.objects(receiver);
        let magics = Magic::of(usage);
        let members = match self.members(member) {
            Members::Named(members) => members.into_iter().map(Some).collect(),
            Members::Any => vec![None],
        };
        let mut found = Vec::new();
        for member in members {
            for magic in magics {
                found.extend(self.magic(*magic, member.as_deref(), &receivers, Dispatch::Late));
            }
            found.push(member.map_or_else(
                || {
                    return Reference::Any {
                        kind: Kind::Property,
                        receivers: receivers.clone(),
                        dispatch: Dispatch::Late,
                    };
                },
                |member| {
                    return Reference::Property {
                        member,
                        receivers: receivers.clone(),
                        dispatch: Dispatch::Late,
                    };
                },
            ));
        }
        found.extend(self.implied_property(receiver, member, usage));
        return found;
    }

    fn called(member: &str, receivers: Classes) -> Option<Reference> {
        if receivers.known().is_empty() && !receivers.is_open() {
            return None;
        }
        return Some(Reference::Method {
            member: member.to_owned(),
            receivers,
            query: Classes::Known(Vec::new()),
            through_this: false,
            names: Vec::new(),
            objects: Vec::new(),
            dispatch: Dispatch::Late,
        });
    }

    fn text_callable(&self, text: &str) -> Vec<Reference> {
        return match callback(text) {
            Callback::Function(function) => vec![Reference::Function {
                candidates: vec![function.to_owned()],
                names: Vec::new(),
                objects: Vec::new(),
            }],
            Callback::Static { class, method } => {
                let class = match ClassReference::relative(class) {
                    Some(ClassReference::Parent(_)) => ClassReference::UsersParent,
                    Some(relative) => relative,
                    None => ClassReference::Named(class.to_owned()),
                };
                vec![Reference::Static {
                    member: method.to_owned(),
                    receivers: self.classes(&class),
                    runs_as: self.runs_as(&class),
                    dispatch: class.dispatch(),
                    names: Vec::new(),
                    objects: Vec::new(),
                }]
            }
            Callback::Instance { class, method } => vec![Reference::Method {
                member: method.to_owned(),
                receivers: Classes::Known(vec![class.to_owned()]),
                query: Classes::Known(Vec::new()),
                through_this: false,
                names: Vec::new(),
                objects: Vec::new(),
                dispatch: Dispatch::Late,
            }],
        };
    }

    fn typed_pair(&self, holder: &TUnion, method: &TUnion) -> Vec<Reference> {
        let receivers = classes_of(holder, self.this, Reading::ClassNames);
        let methods: Vec<Option<String>> = method.types.iter().map(literal_text).collect();
        if methods.is_empty() || methods.iter().any(Option::is_none) {
            return vec![Reference::Any {
                kind: Kind::Method,
                receivers,
                dispatch: Dispatch::Late,
            }];
        }
        return methods
            .into_iter()
            .flatten()
            .map(|member| {
                return Reference::Method {
                    member,
                    receivers: receivers.clone(),
                    query: Classes::Known(Vec::new()),
                    through_this: false,
                    names: Vec::new(),
                    objects: Vec::new(),
                    dispatch: Dispatch::Late,
                };
            })
            .collect();
    }

    fn value_callable(&self, value: &Receiver) -> Vec<Reference> {
        let Some(union) = self.receiver_type(value) else {
            return Self::called(INVOKE, Classes::unknown())
                .into_iter()
                .collect();
        };
        let (callables, values): (Vec<&TAtomic>, Vec<&TAtomic>) = union
            .types
            .iter()
            .partition(|atomic| return callable_source(atomic).is_some());
        let mut found: Vec<Reference> = callables
            .into_iter()
            .filter_map(callable_source)
            .filter_map(|source| return self.invoked_source(source))
            .collect();
        found.extend(Self::called(
            INVOKE,
            classes_in(values, self.this, Reading::Objects),
        ));
        for atomic in union.types.iter() {
            if let Some(text) = literal_text(atomic) {
                found.extend(self.text_callable(&text));
            } else if let TAtomic::Array(array) = atomic
                && let Some((holder, method)) = pair_elements(array)
            {
                found.extend(self.typed_pair(holder, method));
            }
        }
        return found;
    }

    fn rendered_by_arguments(&self, callee: &Callee, arguments: &[(Slot, Span)]) -> Vec<Reference> {
        let (classes, slots) = match callee {
            Callee::New(class) => (self.classes(class), CONTENT_VIEWS.as_slice()),
            Callee::Static {
                class,
                member: Name::Literal(member),
                ..
            } if member.eq_ignore_ascii_case(ROUTE_VIEW) => {
                (self.classes(class), ROUTE_VIEWS.as_slice())
            }
            Callee::Method {
                receiver,
                member: Name::Literal(member),
            } if member.eq_ignore_ascii_case(ROUTE_VIEW) => {
                (self.objects(receiver), ROUTE_VIEWS.as_slice())
            }
            Callee::Function(_) | Callee::Static { .. } | Callee::Method { .. } => {
                return Vec::new();
            }
        };
        let renders = slots.iter().any(|(class, _, _)| {
            return classes.known().iter().any(|known| {
                return self.hierarchy.exists(class) && self.hierarchy.is(known, class);
            });
        });
        if !renders {
            return Vec::new();
        }
        let mut names: Vec<String> = arguments
            .iter()
            .filter(|(slot, _)| {
                return slots
                    .iter()
                    .any(|(_, position, name)| return slot.binds(*position, name, false));
            })
            .filter_map(|(_, span)| return self.type_of(span))
            .flat_map(literal_strings)
            .collect();
        names.sort();
        names.dedup();
        if names.is_empty() {
            return Vec::new();
        }
        return vec![Reference::Method {
            member: RENDERED_BY.to_owned(),
            receivers: Classes::Known(vec![VIEW_FACTORY.to_owned()]),
            query: Classes::Known(Vec::new()),
            through_this: false,
            names,
            objects: Vec::new(),
            dispatch: Dispatch::Late,
        }];
    }

    fn invoked_source(&self, source: FunctionLikeIdentifier) -> Option<Reference> {
        return match source {
            FunctionLikeIdentifier::Closure(_) => None,
            FunctionLikeIdentifier::Function(function) => Some(Reference::Function {
                candidates: vec![function.to_string()],
                names: Vec::new(),
                objects: Vec::new(),
            }),
            FunctionLikeIdentifier::Method(class, method) => {
                let class = self
                    .hierarchy
                    .codebase()
                    .get_class_like(class.as_bytes())
                    .map_or_else(
                        || return class.to_string(),
                        |metadata| {
                            return metadata.original_name.to_string();
                        },
                    );
                Self::called(&method.to_string(), Classes::Known(vec![class]))
            }
        };
    }

    fn callable(&self, callable: &Callable) -> Vec<Reference> {
        return match callable {
            Callable::Text(text) => self.text_callable(text),
            Callable::Value(value) => self.value_callable(value),
            Callable::Pair {
                holder: Holder::Value(receiver),
                method,
            } => {
                let receivers = self.holders(receiver);
                let mut found: Vec<Reference> = Vec::new();
                match self.members(method) {
                    Members::Named(members) => {
                        for member in members {
                            found.extend(self.magic(
                                Magic::Call,
                                Some(&member),
                                &receivers,
                                Dispatch::Late,
                            ));
                            found.push(Reference::Method {
                                member,
                                receivers: receivers.clone(),
                                query: self.query_models(receiver),
                                through_this: late_bound(receiver),
                                names: Vec::new(),
                                objects: Vec::new(),
                                dispatch: Dispatch::Late,
                            });
                        }
                    }
                    Members::Any => {
                        found.extend(self.magic(Magic::Call, None, &receivers, Dispatch::Late));
                        found.push(Reference::Any {
                            kind: Kind::Method,
                            receivers,
                            dispatch: Dispatch::Late,
                        });
                    }
                }
                found
            }
            Callable::Pair {
                holder: Holder::Class(class),
                method,
            } => self.static_calls(class, method, Calling::Class, &[], &[]),
        };
    }

    fn concrete(&self, classes: &Classes) -> Classes {
        let mut concrete = Vec::with_capacity(classes.known().len());
        for class in classes.known() {
            if class == USING_CLASS {
                concrete.extend(self.users.iter().map(|copy| return copy.user.clone()));
            } else if class == USING_PARENT {
                concrete.extend(
                    self.users
                        .iter()
                        .filter_map(|copy| return copy.parent.clone()),
                );
            } else {
                concrete.push(class.clone());
            }
        }
        concrete.sort();
        concrete.dedup();
        return classes.with(concrete);
    }

    fn declared_method(&self, class: &str, member: &str) -> Option<&FunctionLikeMetadata> {
        let codebase = self.hierarchy.codebase();
        if let Some(method) = codebase.get_declaring_method(class.as_bytes(), member.as_bytes()) {
            return Some(method);
        }
        let metadata = codebase.get_class_like(class.as_bytes())?;
        let ancestors = std::iter::once(metadata).chain(
            metadata
                .all_parent_classes
                .iter()
                .filter_map(|parent| return codebase.get_class_like(parent.as_bytes())),
        );
        return ancestors
            .flat_map(|ancestor| return ancestor.mixins.iter())
            .flat_map(|mixin| return mixin.type_union.types.iter())
            .find_map(|atomic| {
                let TAtomic::Object(TObject::Named(mixin)) = atomic else {
                    return None;
                };
                return codebase.get_declaring_method(mixin.name.as_bytes(), member.as_bytes());
            });
    }

    fn methods_of(&self, classes: &Classes, member: &Name) -> (Vec<&FunctionLikeMetadata>, bool) {
        let classes = self.concrete(classes);
        let mut open = classes.is_open();
        let Members::Named(members) = self.members(member) else {
            return (Vec::new(), true);
        };
        let mut found = Vec::new();
        for class in classes.known() {
            for member in &members {
                match self.declared_method(class, member) {
                    Some(method) => found.push(method),
                    None => open = true,
                }
            }
        }
        return (found, open);
    }

    fn callees(&self, callee: &Callee) -> (Vec<&FunctionLikeMetadata>, bool) {
        let codebase = self.hierarchy.codebase();
        return match callee {
            Callee::Function(candidates) => candidates
                .iter()
                .find_map(|candidate| return codebase.get_function(candidate.as_bytes()))
                .map_or((Vec::new(), true), |function| {
                    return (vec![function], false);
                }),
            Callee::Method { receiver, member } => {
                self.methods_of(&self.forwarded(&self.objects(receiver)), member)
            }
            Callee::Static { class, member, .. } => {
                self.methods_of(&self.forwarded(&self.classes(class)), member)
            }
            Callee::New(class) => {
                let classes = self.concrete(&self.classes(class));
                let constructors = classes
                    .known()
                    .iter()
                    .filter_map(|class| {
                        return codebase
                            .get_declaring_method(class.as_bytes(), CONSTRUCTOR.as_bytes());
                    })
                    .collect();
                (constructors, classes.is_open())
            }
        };
    }

    fn enclosing(&self, enclosing: &Enclosing) -> Option<&FunctionLikeMetadata> {
        let codebase = self.hierarchy.codebase();
        return match enclosing {
            Enclosing::Method { class, name } => {
                codebase.get_method(class.as_bytes(), name.as_bytes())
            }
            Enclosing::Function(name) => codebase.get_function(name.as_bytes()),
            Enclosing::Closure(name) => codebase.get_closure(name),
        };
    }

    fn assigned(&self, owner: &Holder, member: &str) -> Option<Resolution> {
        let codebase = self.hierarchy.codebase();
        let classes = match owner {
            Holder::Class(class) => self.classes(class),
            Holder::Value(receiver) => self.objects(receiver),
        };
        let property = format!("${member}");
        let acceptances = classes.known().iter().map(|class| {
            return codebase
                .get_declaring_property(class.as_bytes(), property.as_bytes())
                .map_or(Acceptance::Unknown, |declared| {
                    return self::declared(
                        declared
                            .type_metadata
                            .as_ref()
                            .map(|metadata| return &metadata.type_union),
                    );
                });
        });
        return certainty(acceptances, classes.is_open());
    }

    fn position(&self, position: &Position) -> Option<Resolution> {
        return match position {
            Position::Invoked => Some(Resolution::Typed),
            Position::Argument { callee, slot } => {
                let (functions, open) = self.callees(callee);
                certainty(
                    functions
                        .into_iter()
                        .filter_map(|function| return accepts(function, slot)),
                    open,
                )
            }
            Position::Returned(enclosing) => {
                let acceptance =
                    self.enclosing(enclosing)
                        .map_or(Acceptance::Unknown, |function| {
                            return declared(
                                function
                                    .return_type_metadata
                                    .as_ref()
                                    .filter(|metadata| return !metadata.inferred)
                                    .or(function.return_type_declaration_metadata.as_ref())
                                    .map(|metadata| return &metadata.type_union),
                            );
                        });
                certainty(std::iter::once(acceptance), false)
            }
            Position::Assigned { owner, member } => self.assigned(owner, member),
            Position::Defaulted {
                enclosing,
                parameter,
            } => {
                let acceptance =
                    self.enclosing(enclosing)
                        .map_or(Acceptance::Unknown, |function| {
                            return declared(
                                named_parameter(function, parameter)
                                    .and_then(|parameter| return parameter.type_metadata.as_ref())
                                    .map(|metadata| return &metadata.type_union),
                            );
                        });
                certainty(std::iter::once(acceptance), false)
            }
        };
    }

    fn flattened_union(&self, value: &Receiver) -> Flattened {
        let Some(union) = self.receiver_type(value) else {
            return Flattened::Unknown;
        };
        let mut atomics = Vec::new();
        flattened_atomics(&union, &mut atomics);
        return union_of(atomics).map_or(Flattened::Empty, Flattened::Values);
    }

    fn flattened(&self, value: &Receiver) -> Classes {
        return match self.flattened_union(value) {
            Flattened::Unknown => Classes::unknown(),
            Flattened::Empty => Classes::Known(Vec::new()),
            Flattened::Values(union) => classes_of(&union, self.this, Reading::Objects),
        };
    }

    fn conversions(&self, value: &Receiver, conversion: Conversion) -> Vec<Reference> {
        let mut found: Vec<Reference> = self.converted(value, conversion).into_iter().collect();
        found.extend(self.implied_conversion(value, conversion));
        found.extend(match conversion {
            Conversion::Text => self.collected(value, TO_STRING, false),
            Conversion::Json => self.collected(value, JSON_SERIALIZE, true),
        });
        return found;
    }

    fn converted(&self, value: &Receiver, conversion: Conversion) -> Option<Reference> {
        return match conversion {
            Conversion::Text => Self::called(TO_STRING, self.objects(value)),
            Conversion::Json => Self::called(JSON_SERIALIZE, self.flattened(value)),
        };
    }

    fn lacking(&self, classes: &Classes, method: &str) -> Classes {
        let codebase = self.hierarchy.codebase();
        return classes.with(
            classes
                .known()
                .iter()
                .filter(|class| return !codebase.method_exists(class.as_bytes(), method.as_bytes()))
                .cloned()
                .collect(),
        );
    }

    fn excluding(&self, classes: &Classes, family: &str) -> Classes {
        return classes.with(
            classes
                .known()
                .iter()
                .filter(|class| return !self.hierarchy.is(class, family))
                .cloned()
                .collect(),
        );
    }

    fn produced_iterators(&self, aggregates: &Classes) -> Vec<String> {
        let mut produced = Vec::new();
        for class in aggregates.known() {
            let Some(returned) = self
                .declared_method(class, GET_ITERATOR)
                .and_then(|method| return method.return_type_metadata.as_ref())
            else {
                continue;
            };
            produced.extend(
                classes_of(&returned.type_union, Some(class), Reading::Objects)
                    .known()
                    .iter()
                    .cloned(),
            );
        }
        return produced;
    }

    fn iterated(&self, value: &Receiver, iteration: Iteration) -> Vec<Reference> {
        let receivers = self.objects(value);
        let aggregates = self.excluding(&receivers, ITERATOR);
        let mut iterators = self
            .excluding(&receivers, ITERATOR_AGGREGATE)
            .known()
            .to_vec();
        iterators.extend(self.produced_iterators(&aggregates));
        iterators.sort();
        iterators.dedup();
        let iterators = receivers.with(iterators);
        return std::iter::once(Self::called(GET_ITERATOR, aggregates))
            .chain(
                iteration
                    .methods()
                    .into_iter()
                    .map(|member| return Self::called(member, iterators.clone())),
            )
            .flatten()
            .collect();
    }

    fn implicit(&self, value: &Receiver, call: Implicit) -> Vec<Reference> {
        let calls = |members: &[&str], receivers: &Classes| {
            return members
                .iter()
                .filter_map(|member| return Self::called(member, receivers.clone()))
                .collect::<Vec<Reference>>();
        };
        return match call {
            Implicit::Converted(conversion) => {
                self.converted(value, conversion).into_iter().collect()
            }
            Implicit::Offset(usage) => {
                let offsets: Vec<&str> = Magic::of(usage)
                    .iter()
                    .filter_map(|magic| return magic.offset())
                    .collect();
                calls(&offsets, &self.objects(value))
            }
            Implicit::Iterated(iteration) => self.iterated(value, iteration),
            Implicit::Counted => calls(&[COUNT], &self.objects(value)),
            Implicit::Cloned => calls(&[CLONE, DESTRUCTOR], &self.objects(value)),
            Implicit::Serialized => {
                let receivers = self.reachable(&self.flattened(value), Some(SERIALIZE));
                let mut found = calls(&[SERIALIZE], &receivers);
                found.extend(calls(&[SLEEP], &self.lacking(&receivers, SERIALIZE)));
                found
            }
            Implicit::Exported => {
                calls(&[SET_STATE], &self.reachable(&self.flattened(value), None))
            }
            Implicit::Dumped => calls(
                &[DEBUG_INFO],
                &self.reachable(&self.flattened(value), Some(DEBUG_INFO)),
            ),
        };
    }

    fn held(&self, class: &str, own: Option<&str>) -> Option<Vec<TUnion>> {
        let codebase = self.hierarchy.codebase();
        if let Some(own) = own
            && codebase.method_exists(class.as_bytes(), own.as_bytes())
        {
            return self
                .declared_method(class, own)
                .and_then(|method| return method.return_type_metadata.as_ref())
                .map(|returned| return vec![returned.type_union.clone()]);
        }
        let metadata = codebase.get_class_like(class.as_bytes())?;
        let mut properties: Vec<&Word> = metadata.declaring_property_ids.keys().collect();
        properties.sort_unstable();
        let mut held = Vec::with_capacity(properties.len());
        for property in properties {
            let declared =
                codebase.get_declaring_property(class.as_bytes(), property.as_bytes())?;
            if declared.flags.is_static() {
                continue;
            }
            held.push(declared.type_metadata.as_ref()?.type_union.clone());
        }
        return Some(held);
    }

    fn reachable(&self, roots: &Classes, own: Option<&str>) -> Classes {
        let mut reached = roots.known().to_vec();
        let mut open = roots.is_open();
        let mut index = 0;
        while let Some(class) = reached.get(index).cloned() {
            index = index.saturating_add(1);
            let Some(held) = self.held(&class, own) else {
                open = true;
                continue;
            };
            for union in held {
                let mut atomics = Vec::new();
                flattened_atomics(&union, &mut atomics);
                let classes = classes_in(&atomics, Some(&class), Reading::Objects);
                open |= classes.is_open();
                for found in classes.known() {
                    if !reached
                        .iter()
                        .any(|known| return known.eq_ignore_ascii_case(found))
                    {
                        reached.push(found.clone());
                    }
                }
            }
        }
        if open {
            return Classes::Open(reached);
        }
        return Classes::Known(reached);
    }

    fn allowed_classes(&self, options: &Receiver) -> Classes {
        let Some(union) = self.receiver_type(options) else {
            return Classes::unknown();
        };
        let mut allowed = Vec::new();
        for atomic in union.types.iter() {
            let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
                return Classes::unknown();
            };
            let Some((_, listed)) = keyed
                .known_items
                .as_ref()
                .and_then(|known| return known.get(&ArrayKey::String(word(ALLOWED_CLASSES))))
            else {
                return Classes::unknown();
            };
            for entry in listed.types.iter() {
                match entry {
                    TAtomic::Scalar(TScalar::Bool(boolean)) if boolean.value == Some(false) => {}
                    TAtomic::Array(array) => {
                        let (_, items) = array_items(array);
                        for item in items {
                            let classes = classes_of(item, self.this, Reading::ClassNames);
                            if classes.is_open() {
                                return Classes::unknown();
                            }
                            allowed.extend(classes.known().iter().cloned());
                        }
                    }
                    _ => return Classes::unknown(),
                }
            }
        }
        allowed.sort();
        allowed.dedup();
        return Classes::Known(allowed);
    }

    fn unserialized(&self, options: Option<&Receiver>) -> Vec<Reference> {
        let created = options.map_or(Classes::unknown(), |options| {
            return self.allowed_classes(options);
        });
        return [
            Self::called(UNSERIALIZE, created.clone()),
            Self::called(WAKEUP, self.lacking(&created, UNSERIALIZE)),
            Self::called(DESTRUCTOR, created),
        ]
        .into_iter()
        .flatten()
        .collect();
    }

    fn native_types(&self, position: &Position) -> (Vec<&TUnion>, bool) {
        let codebase = self.hierarchy.codebase();
        return match position {
            Position::Argument { callee, slot } => {
                let (functions, open) = self.callees(callee);
                let natives = functions
                    .into_iter()
                    .filter_map(|function| {
                        let parameter = parameter(function, slot)?;
                        if function.flags.is_magic_method() {
                            return parameter.type_metadata.as_ref();
                        }
                        return parameter.type_declaration_metadata.as_ref();
                    })
                    .map(|metadata| return &metadata.type_union)
                    .collect();
                (natives, open)
            }
            Position::Returned(enclosing) => self.enclosing(enclosing).map_or_else(
                || return (Vec::new(), true),
                |function| {
                    return (
                        function
                            .return_type_declaration_metadata
                            .iter()
                            .map(|metadata| return &metadata.type_union)
                            .collect(),
                        false,
                    );
                },
            ),
            Position::Assigned { owner, member } => {
                let classes = match owner {
                    Holder::Class(class) => self.classes(class),
                    Holder::Value(receiver) => self.objects(receiver),
                };
                let property = format!("${member}");
                let natives = classes
                    .known()
                    .iter()
                    .filter_map(|class| {
                        return codebase
                            .get_declaring_property(class.as_bytes(), property.as_bytes());
                    })
                    .filter_map(|declared| return declared.type_declaration_metadata.as_ref())
                    .map(|metadata| return &metadata.type_union)
                    .collect();
                (natives, classes.is_open())
            }
            Position::Invoked | Position::Defaulted { .. } => (Vec::new(), false),
        };
    }

    fn passes_as_object(&self, union: &TUnion, class: &str) -> bool {
        let codebase = self.hierarchy.codebase();
        return union.types.iter().any(|atomic| {
            return match atomic {
                TAtomic::Mixed(_) | TAtomic::Object(TObject::Any) => true,
                TAtomic::Object(TObject::Named(named)) => {
                    self.hierarchy.is(class, &named.name.to_string())
                }
                TAtomic::Callable(_) => codebase.method_exists(class.as_bytes(), INVOKE.as_bytes()),
                TAtomic::Iterable(_) => self.hierarchy.is(class, TRAVERSABLE),
                _ => false,
            };
        });
    }

    fn coerced(&self, position: &Position, value: &Receiver) -> Option<(Reference, Resolution)> {
        let receivers = self.objects(value);
        if receivers.known().is_empty() && !receivers.is_open() {
            return None;
        }
        let (natives, open) = self.native_types(position);
        let textual: Vec<&TUnion> = natives
            .into_iter()
            .filter(|union| return takes_text(union))
            .collect();
        if textual.is_empty() && !open {
            return None;
        }
        let coerced = receivers
            .known()
            .iter()
            .filter(|class| {
                return open
                    || textual
                        .iter()
                        .any(|union| return !self.passes_as_object(union, class));
            })
            .cloned()
            .collect();
        let certainty = if textual.is_empty() {
            Resolution::ByName
        } else {
            Resolution::Typed
        };
        return Self::called(TO_STRING, receivers.with(coerced))
            .map(|reference| return (reference, certainty));
    }

    fn supply(&self, supplied: &Supplied) -> Supply {
        return Supply {
            arity: supplied.arity,
            objects: supplied
                .positional
                .iter()
                .map(|span| {
                    let classes = classes_of(self.type_of(span)?, self.this, Reading::Objects);
                    return (!classes.is_open() && !classes.known().is_empty())
                        .then(|| return classes.known().to_vec());
                })
                .collect(),
        };
    }

    fn call_site(
        &self,
        callee: &Callee,
        first_argument: Option<&FirstArgument>,
        supplied: Option<&Supplied>,
        responded: bool,
    ) -> Vec<Reference> {
        return match callee {
            Callee::Function(candidates) => vec![Reference::Function {
                candidates: candidates.clone(),
                names: self.names(first_argument),
                objects: self.dispatched(first_argument),
            }],
            Callee::Method { receiver, member } => {
                let mut found = self.method_call(receiver, member, first_argument);
                if responded {
                    let collected = (first_argument.is_none()
                        && matches!(member, Name::Literal(member) if member.eq_ignore_ascii_case(COLLECTS_RESOURCES)))
                    .then(|| {
                        return Reference::Handed {
                            moment: Moment::Collected,
                            classes: self.elements(receiver),
                        };
                    });
                    found.extend(Self::responding(&found, collected));
                }
                found
            }
            Callee::Static {
                class,
                member,
                calling,
            } => {
                let mut found = self.static_calls(
                    class,
                    member,
                    *calling,
                    &self.names(first_argument),
                    &self.dispatched(first_argument),
                );
                if responded {
                    found.extend(self.resource_factory(class, member));
                    found.extend(Self::responding(&found, None));
                }
                found
            }
            Callee::New(class) => {
                let classes = self.classes(class);
                let mut found = if responded {
                    self.collected_resources(&classes)
                } else {
                    Vec::new()
                };
                found.push(Reference::New {
                    classes,
                    dispatch: class.dispatch(),
                    supply: supplied.map(|supplied| return self.supply(supplied)),
                    prefix: class.prefix().map(str::to_owned),
                });
                found
            }
        };
    }

    fn responding(found: &[Reference], collected: Option<Reference>) -> Vec<Reference> {
        return found
            .iter()
            .filter(|reference| {
                return matches!(
                    reference,
                    Reference::Method { member, .. } | Reference::Static { member, .. } if responds(member)
                );
            })
            .cloned()
            .chain(collected)
            .map(|reference| return Reference::Responded(Box::new(reference)))
            .collect();
    }

    fn resource_factory(&self, class: &ClassReference, member: &Name) -> Vec<Reference> {
        let Name::Literal(member) = member else {
            return Vec::new();
        };
        if !member.eq_ignore_ascii_case(RESOURCE_COLLECTION_FACTORY) {
            return Vec::new();
        }
        let classes = self.runs_as(class);
        let resources: Vec<String> = classes
            .known()
            .iter()
            .filter(|resource| return self.hierarchy.is(resource, JSON_RESOURCE))
            .cloned()
            .collect();
        return Self::mapped_items(resources);
    }

    fn resolved_items(collected: &Classes) -> Vec<Reference> {
        return RESOURCE_ITEM_CALLS
            .iter()
            .filter_map(|member| return Self::called(member, collected.clone()))
            .collect();
    }

    fn mapped_items(collected: Vec<String>) -> Vec<Reference> {
        if collected.is_empty() {
            return Vec::new();
        }
        let constructed = Reference::Static {
            member: CONSTRUCTOR.to_owned(),
            receivers: Classes::Known(collected.clone()),
            runs_as: Classes::Known(collected.clone()),
            dispatch: Dispatch::Exact,
            names: Vec::new(),
            objects: Vec::new(),
        };
        let mut found = Self::resolved_items(&Classes::Known(collected));
        found.push(constructed);
        return found;
    }

    fn collected_resources(&self, classes: &Classes) -> Vec<Reference> {
        let collected: Vec<String> = classes
            .known()
            .iter()
            .filter(|class| return self.hierarchy.is(class, RESOURCE_COLLECTION))
            .flat_map(|class| return self.collects(class))
            .collect();
        return Self::mapped_items(collected);
    }

    fn collects(&self, collection: &str) -> Vec<String> {
        let codebase = self.hierarchy.codebase();
        let Some(metadata) = codebase.get_class_like(collection.as_bytes()) else {
            return Vec::new();
        };
        let named = |union: &TUnion| {
            return classes_of(union, Some(collection), Reading::ClassNames)
                .known()
                .to_vec();
        };
        if let Some(attribute) = metadata.attributes.iter().find(|attribute| {
            return attribute
                .name
                .as_bytes()
                .eq_ignore_ascii_case(COLLECTS_ATTRIBUTE.as_bytes());
        }) {
            return attribute
                .arguments
                .first()
                .and_then(|argument| return argument.value_type.as_ref())
                .map_or_else(Vec::new, named);
        }
        let declared = codebase
            .get_declaring_property(collection.as_bytes(), COLLECTS_PROPERTY.as_bytes())
            .and_then(|property| return property.default_type_metadata.as_ref())
            .map_or_else(Vec::new, |default| return named(&default.type_union));
        if !declared.is_empty() {
            return declared;
        }
        let name = metadata.original_name.to_string();
        let Some(head) = name.strip_suffix(COLLECTION_SUFFIX) else {
            return Vec::new();
        };
        return ["", RESOURCE_SUFFIX]
            .into_iter()
            .map(|suffix| return format!("{head}{suffix}"))
            .find(|candidate| return self.hierarchy.exists(candidate))
            .into_iter()
            .collect();
    }

    fn class_constant(&self, class: &ClassReference, member: &Name) -> Vec<Reference> {
        let classes = self.classes(class);
        let dispatch = class.dispatch();
        return self.named_members(member, Kind::Constant, &classes, dispatch, |member| {
            return Reference::ClassConstant {
                member,
                classes: classes.clone(),
                dispatch,
            };
        });
    }

    fn static_property(&self, class: &ClassReference, member: &Name) -> Vec<Reference> {
        let receivers = self.classes(class);
        let dispatch = class.dispatch();
        return self.named_members(member, Kind::Property, &receivers, dispatch, |member| {
            return Reference::Property {
                member,
                receivers: receivers.clone(),
                dispatch,
            };
        });
    }

    fn placed(&self, position: &Position, callable: &Callable) -> Vec<(Reference, Resolution)> {
        let Some(certainty) = self.position(position) else {
            return Vec::new();
        };
        return self
            .callable(callable)
            .into_iter()
            .map(|reference| return (reference, certainty))
            .collect();
    }

    fn met_site(&self, moment: Moment, handed: &Handed, by: &By) -> Vec<(Reference, Resolution)> {
        let mut found = self.handed(moment, handed, by);
        found.extend(self.responded(moment, handed, by));
        return found;
    }

    pub(crate) fn resolve(&self, site: &Site) -> Vec<(Reference, Resolution)> {
        return match site {
            Site::Call {
                callee,
                first_argument,
                supplied,
                responded,
            } => typed(self.call_site(
                callee,
                first_argument.as_ref(),
                supplied.as_ref(),
                *responded,
            )),
            Site::Constant { candidates } => typed(vec![Reference::Constant {
                candidates: candidates.clone(),
            }]),
            Site::ClassConstant { class, member } => typed(self.class_constant(class, member)),
            Site::Property {
                receiver,
                member,
                usage,
                ..
            } => typed(self.property(receiver, member, *usage)),
            Site::StaticProperty { class, member } => typed(self.static_property(class, member)),
            Site::Callable { position, callable } => self.placed(position, callable),
            Site::Converted { value, conversion } => typed(self.conversions(value, *conversion)),
            Site::Implicit { value, call } => typed(self.implicit(value, *call)),
            Site::Unserialized { options } => typed(self.unserialized(options.as_ref())),
            Site::Coerced { position, value } => {
                self.coerced(position, value).into_iter().collect()
            }
            Site::Arguments { callee, arguments } => {
                let mut found = self.implied_call(callee, arguments);
                found.extend(self.rendered_by_arguments(callee, arguments));
                typed(found)
            }
            Site::Tested(probe) => typed(self.tested(probe)),
            Site::Passed(passage) => typed(self.passing(passage)),
            Site::Handed { moment, handed, by } => self.met_site(*moment, handed, by),
            Site::Rules { names, validating } => self.ruled(names, validating),
            Site::Conventional {
                callee,
                arguments,
                via,
            } => self.conventional(callee, arguments, via.as_ref()),
        };
    }

    fn recipient(&self, callee: &Callee) -> Recipient {
        let call = |classes: &Classes, member: &Name| {
            return Recipient::Call {
                classes: self.forwarded(classes),
                members: match self.members(member) {
                    Members::Named(members) => Some(members),
                    Members::Any => None,
                },
            };
        };
        return match callee {
            Callee::Function(candidates) => Recipient::Function {
                candidates: candidates.clone(),
                declared: candidates.iter().any(|candidate| {
                    return self
                        .hierarchy
                        .codebase()
                        .get_function(candidate.as_bytes())
                        .is_some();
                }),
            },
            Callee::Method { receiver, member } => call(&self.objects(receiver), member),
            Callee::Static { class, member, .. } => call(&self.classes(class), member),
            Callee::New(class) => Recipient::Call {
                classes: self.classes(class),
                members: Some(vec![CONSTRUCTOR.to_owned()]),
            },
        };
    }

    fn ruled(&self, names: &[String], validating: &Validating) -> Vec<(Reference, Resolution)> {
        let certainty = match validating {
            Validating::Returned(enclosing) => Some(returned_rules(self.hierarchy, enclosing)),
            Validating::Call { callee, slot } => {
                validation(self.hierarchy, &self.recipient(callee), slot)
            }
        };
        return certainty.map_or_else(Vec::new, |certainty| {
            return vec![(
                Reference::Ruled {
                    names: names.to_vec(),
                },
                certainty,
            )];
        });
    }

    fn elements(&self, value: &Receiver) -> Classes {
        let Some(union) = self.receiver_type(value) else {
            return Classes::unknown();
        };
        let mut open = false;
        let mut found = Vec::new();
        for atomic in union.types.iter() {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                continue;
            };
            let class = named.name.to_string();
            let values = (self.hierarchy.exists(ENUMERABLE)
                && self.hierarchy.is(&class, ENUMERABLE))
            .then(|| {
                return self.template_argument(
                    &class,
                    named.get_type_parameters(),
                    ENUMERABLE,
                    VALUE_TEMPLATE,
                );
            })
            .flatten();
            let Some(values) = values else {
                open = true;
                continue;
            };
            let elements = classes_of(&values, self.this, Reading::Objects);
            open |= elements.is_open();
            found.extend(elements.known().iter().cloned());
        }
        found.sort();
        found.dedup();
        return if open {
            Classes::Open(found)
        } else {
            Classes::Known(found)
        };
    }

    fn handed_classes(&self, moment: Moment, handed: &Handed) -> Classes {
        let reading = match moment {
            Moment::Thrown | Moment::Reported => Reading::ClassNames,
            Moment::Resolved | Moment::Responded | Moment::Collected => Reading::Objects,
        };
        return match handed {
            Handed::Declared(classes) => Classes::Known(classes.clone()),
            Handed::Value(value) => self
                .receiver_type(value)
                .map_or(Classes::unknown(), |union| {
                    return classes_of(&union, self.this, reading);
                }),
        };
    }

    fn handed(&self, moment: Moment, handed: &Handed, by: &By) -> Vec<(Reference, Resolution)> {
        let classes = self.handed_classes(moment, handed);
        if classes.known().is_empty() && !classes.is_open() {
            return Vec::new();
        }
        let Some(certainty) = self.met(moment, by) else {
            return Vec::new();
        };
        if certainty == Resolution::ByName && classes.known().is_empty() {
            return Vec::new();
        }
        return vec![(Reference::Handed { moment, classes }, certainty)];
    }

    fn met(&self, moment: Moment, by: &By) -> Option<Resolution> {
        return match by {
            By::Code => Some(Resolution::Typed),
            By::Invocation(invoked) => self
                .invoked(moment, invoked)
                .map(|invocation| return invocation.certainty()),
        };
    }

    fn invoked(&self, moment: Moment, invoked: &Invoked) -> Option<Invocation> {
        let recipient = invoked
            .recipient
            .as_ref()
            .map(|callee| return self.recipient(callee));
        return invocation(
            self.hierarchy,
            moment,
            &invoked.enclosing,
            recipient.as_ref(),
        );
    }

    pub(crate) fn route_action(&self, site: &Site) -> Option<Action> {
        let Site::Handed {
            moment,
            by: By::Invocation(invoked),
            ..
        } = site
        else {
            return None;
        };
        return match self.invoked(*moment, invoked)? {
            Invocation::Routed(action) => Some(action),
            Invocation::Proven | Invocation::Unproven => None,
        };
    }

    fn responded(&self, moment: Moment, handed: &Handed, by: &By) -> Vec<(Reference, Resolution)> {
        let (Moment::Responded, Handed::Value(value)) = (moment, handed) else {
            return Vec::new();
        };
        let Some(certainty) = self.met(moment, by) else {
            return Vec::new();
        };
        let proven = match by {
            By::Code => true,
            By::Invocation(invoked) => {
                matches!(self.invoked(moment, invoked), Some(Invocation::Proven))
            }
        };
        return self
            .encoded(value, Encoding::Route)
            .into_iter()
            .filter(|reference| return proven || !reference.receivers_unknown())
            .map(|reference| return (reference, certainty))
            .collect();
    }

    fn bound<'s>(
        &self,
        callee: &Callee,
        arguments: &'s [(Slot, Receiver)],
        parameter: &str,
    ) -> Option<&'s Receiver> {
        let (functions, _) = self.callees(callee);
        let position = functions.iter().find_map(|function| {
            return function.parameters.iter().position(|declared| {
                return parameter_name(declared.name.0.as_bytes()) == parameter;
            });
        });
        return arguments
            .iter()
            .find(|(slot, _)| {
                return position.map_or_else(
                    || return matches!(slot, Slot::Named(name) if name == parameter),
                    |position| return slot.binds(position, parameter, false),
                );
            })
            .map(|(_, value)| return value);
    }

    fn convention_certainty(&self, owner: &Owner, callee: &Callee) -> Option<Resolution> {
        let codebase = self.hierarchy.codebase();
        let (classes, members, member, receivers) = match (owner, callee) {
            (Owner::Function(name), Callee::Function(candidates)) => {
                return candidates
                    .iter()
                    .find(|candidate| return codebase.get_function(candidate.as_bytes()).is_some())
                    .filter(|function| return function.eq_ignore_ascii_case(name))
                    .map(|_| return Resolution::Typed);
            }
            (Owner::Function(_), _) => return None,
            (
                Owner::Methods { classes, members },
                Callee::Method {
                    receiver,
                    member: Name::Literal(member),
                },
            ) => (
                classes,
                members,
                member.as_str(),
                self.forwarded(&self.objects(receiver)),
            ),
            (
                Owner::Methods { classes, members },
                Callee::Static {
                    class,
                    member: Name::Literal(member),
                    ..
                },
            ) => (
                classes,
                members,
                member.as_str(),
                self.forwarded(&self.classes(class)),
            ),
            (Owner::Methods { classes, members }, Callee::New(class)) => {
                (classes, members, CONSTRUCTOR, self.classes(class))
            }
            (
                Owner::Methods { .. },
                Callee::Method { .. } | Callee::Static { .. } | Callee::Function(_),
            ) => {
                return None;
            }
        };
        if !members
            .iter()
            .any(|listed| return listed.eq_ignore_ascii_case(member))
        {
            return None;
        }
        return receivers.matching(|receiver| {
            return self.hierarchy.exists(receiver)
                && classes.iter().any(|class| {
                    return self.hierarchy.exists(class) && self.hierarchy.is(receiver, class);
                });
        });
    }

    fn conventional(
        &self,
        callee: &Callee,
        arguments: &[(Slot, Receiver)],
        via: Option<&Name>,
    ) -> Vec<(Reference, Resolution)> {
        let mut found = Vec::new();
        for convention in &CONVENTIONS {
            let Some(certainty) = self.convention_certainty(&convention.owner, callee) else {
                continue;
            };
            let Some(value) = self.bound(callee, arguments, convention.parameter) else {
                continue;
            };
            let references = match convention.handling {
                Handling::Invokes(invokable) => {
                    let members = self.invoked_members(invokable, callee, arguments, via);
                    self.invokables(invokable, value, &members)
                }
                Handling::Encodes(encoding) => self.encoded(value, encoding),
            };
            found.extend(
                references
                    .into_iter()
                    .map(|reference| return (reference, certainty)),
            );
        }
        return found;
    }

    fn invoked_members(
        &self,
        invokable: Invokable,
        callee: &Callee,
        arguments: &[(Slot, Receiver)],
        via: Option<&Name>,
    ) -> Members {
        return match invokable {
            Invokable::Callback { default, method } => {
                let Some(named) =
                    method.and_then(|method| return self.bound(callee, arguments, method))
                else {
                    return Members::Named(vec![default.to_owned()]);
                };
                let named = self
                    .receiver_type(named)
                    .map_or_else(Vec::new, |union| return literal_strings(&union));
                if named.is_empty() {
                    Members::Any
                } else {
                    Members::Named(named)
                }
            }
            Invokable::Action => Members::Named(vec![INVOKABLE.to_owned()]),
            Invokable::Pipe => via.map_or_else(
                || return Members::Named(vec![HANDLE.to_owned()]),
                |via| return self.members(via),
            ),
            Invokable::Handler => Members::Named(vec![HANDLE.to_owned()]),
        };
    }

    fn invokable_classes(&self, invokable: Invokable, union: &TUnion, found: &mut Handlers) {
        for atomic in union.types.iter() {
            if let Some(text) = literal_text(atomic) {
                let (class, method) = match invokable {
                    Invokable::Callback { .. } | Invokable::Action => {
                        class_callback(&text).map_or((text.as_str(), None), |(class, method)| {
                            return (class, Some(method));
                        })
                    }
                    Invokable::Pipe => (text.split(':').next().unwrap_or_default(), None),
                    Invokable::Handler => (text.as_str(), None),
                };
                let class = class.trim_start_matches('\\').to_owned();
                match method {
                    Some(method) => found.explicit.push((class, method.to_owned())),
                    None => found.named.push(class),
                }
                continue;
            }
            match (invokable, atomic) {
                (_, TAtomic::Scalar(TScalar::ClassLikeString(_))) => {
                    let classes = classes_of(
                        &TUnion::from_atomic(atomic.clone()),
                        self.this,
                        Reading::ClassNames,
                    );
                    found.open |= classes.is_open();
                    found.named.extend(classes.known().iter().cloned());
                }
                (Invokable::Pipe, TAtomic::Object(_)) => {
                    let classes = classes_of(
                        &TUnion::from_atomic(atomic.clone()),
                        self.this,
                        Reading::Objects,
                    );
                    found.open |= classes.is_open();
                    found.objects.extend(classes.known().iter().cloned());
                }
                (Invokable::Pipe | Invokable::Handler, TAtomic::Array(array)) => {
                    for item in array_items(array).1 {
                        self.invokable_classes(invokable, item, found);
                    }
                }
                (Invokable::Action, TAtomic::Array(TArray::Keyed(keyed))) => {
                    if let Some((_, uses)) = keyed
                        .known_items
                        .as_ref()
                        .and_then(|known| return known.get(&ArrayKey::String(word(USES))))
                    {
                        self.invokable_classes(invokable, uses, found);
                    }
                }
                (
                    _,
                    TAtomic::Scalar(TScalar::String(_) | TScalar::Generic | TScalar::ArrayKey)
                    | TAtomic::Mixed(_),
                ) => {
                    found.open = true;
                }
                _ => {}
            }
        }
    }

    fn invokables(
        &self,
        invokable: Invokable,
        value: &Receiver,
        members: &Members,
    ) -> Vec<Reference> {
        let mut invoked = Handlers::default();
        match self.receiver_type(value) {
            Some(union) => self.invokable_classes(invokable, &union, &mut invoked),
            None => invoked.open = true,
        }
        let codebase = self.hierarchy.codebase();
        let declares = |class: &str, member: &str| {
            return codebase.method_exists(class.as_bytes(), member.as_bytes());
        };
        let falls_back = matches!(invokable, Invokable::Pipe | Invokable::Handler);
        let mut found: Vec<Reference> = invoked
            .explicit
            .iter()
            .filter_map(|(class, method)| {
                return Self::called(method, Classes::Known(vec![class.clone()]));
            })
            .collect();
        let calls = |class: &str, preferred: Option<&str>| -> Vec<Reference> {
            let Members::Named(names) = members else {
                return vec![Reference::Any {
                    kind: Kind::Method,
                    receivers: Classes::Known(vec![class.to_owned()]),
                    dispatch: Dispatch::Late,
                }];
            };
            return names
                .iter()
                .map(|name| {
                    if let Some(preferred) = preferred {
                        return preferred;
                    }
                    if falls_back && !declares(class, name) {
                        return INVOKABLE;
                    }
                    return name.as_str();
                })
                .filter_map(|member| {
                    return Self::called(member, Classes::Known(vec![class.to_owned()]));
                })
                .collect();
        };
        for class in &invoked.named {
            found.extend(calls(class, None));
        }
        for class in &invoked.objects {
            let preferred = declares(class, INVOKABLE).then_some(INVOKABLE);
            found.extend(calls(class, preferred));
        }
        if invoked.open {
            let mut names = match members {
                Members::Named(names) => names.clone(),
                Members::Any => Vec::new(),
            };
            if falls_back {
                names.push(INVOKABLE.to_owned());
            }
            if matches!(members, Members::Any) {
                found.push(Reference::Any {
                    kind: Kind::Method,
                    receivers: Classes::unknown(),
                    dispatch: Dispatch::Late,
                });
            }
            found.extend(
                names
                    .iter()
                    .filter_map(|name| return Self::called(name, Classes::unknown())),
            );
        }
        return found;
    }

    fn encoded(&self, value: &Receiver, encoding: Encoding) -> Vec<Reference> {
        let mut found = self.receiver_type(value).map_or_else(
            || {
                return possible_serialisers(encoding)
                    .iter()
                    .filter_map(|member| return Self::called(member, Classes::unknown()))
                    .collect();
            },
            |union| return self.serialised(&union, encoding),
        );
        if !matches!(self.flattened_union(value), Flattened::Empty) {
            found.extend(self.implied_conversion(value, Conversion::Json));
        }
        return found;
    }

    fn serialised(&self, union: &TUnion, encoding: Encoding) -> Vec<Reference> {
        let mut found = Vec::new();
        for atomic in union.types.iter() {
            if let TAtomic::Array(array) = atomic {
                for item in array_items(array).1 {
                    found.extend(self.serialised(item, Encoding::Encoded));
                }
                continue;
            }
            let classes = classes_of(
                &TUnion::from_atomic(atomic.clone()),
                self.this,
                Reading::Objects,
            );
            for class in classes.known() {
                let entries = serialisation_entries(self.hierarchy, class, encoding);
                found.extend(entries.iter().filter_map(|member| {
                    return Self::called(member, Classes::Known(vec![class.clone()]));
                }));
                found.extend(self.items(atomic, &entries));
            }
            found.extend(self.resource_items(atomic));
            if classes.is_open() {
                found.extend(
                    possible_serialisers(encoding)
                        .iter()
                        .filter_map(|member| return Self::called(member, Classes::unknown())),
                );
            }
        }
        return found;
    }

    fn resource_items(&self, atomic: &TAtomic) -> Vec<Reference> {
        let TAtomic::Object(TObject::Named(named)) = atomic else {
            return Vec::new();
        };
        let class = named.name.to_string();
        if !self.hierarchy.exists(RESOURCE_COLLECTION)
            || !self.hierarchy.is(&class, RESOURCE_COLLECTION)
        {
            return Vec::new();
        }
        let collected = named
            .get_type_parameters()
            .and_then(<[TUnion]>::last)
            .map_or_else(
                || {
                    let collects = self.collects(&class);
                    if collects.is_empty() {
                        return Classes::unknown();
                    }
                    return Classes::Known(collects);
                },
                |parameter| return classes_of(parameter, self.this, Reading::Objects),
            );
        return Self::resolved_items(&collected);
    }

    fn items(&self, atomic: &TAtomic, members: &[&str]) -> Vec<Reference> {
        let TAtomic::Object(TObject::Named(named)) = atomic else {
            return Vec::new();
        };
        if members.iter().any(|member| {
            return RESOURCE_SERIALISERS
                .iter()
                .any(|serialiser| return serialiser.eq_ignore_ascii_case(member));
        }) {
            let resources = self.resource_items(atomic);
            if !resources.is_empty() {
                return resources;
            }
        }
        let class = named.name.to_string();
        if !self.hierarchy.exists(ENUMERABLE) || !self.hierarchy.is(&class, ENUMERABLE) {
            return Vec::new();
        }
        let reached = serialisation_chain(self.hierarchy, &class, members);
        let Some(encoding) = item_encoding(&reached) else {
            return Vec::new();
        };
        let Some(values) = self.template_argument(
            &class,
            named.get_type_parameters(),
            ENUMERABLE,
            VALUE_TEMPLATE,
        ) else {
            return Vec::new();
        };
        return self.serialised(&values, encoding);
    }

    fn method_call(
        &self,
        receiver: &Receiver,
        member: &Name,
        first_argument: Option<&FirstArgument>,
    ) -> Vec<Reference> {
        let mut found = self.instance_calls(
            receiver,
            member,
            &self.names(first_argument),
            &self.dispatched(first_argument),
        );
        if let Name::Literal(member) = member {
            found.extend(self.collected(receiver, member, false));
        }
        return found;
    }

    fn collected(&self, value: &Receiver, member: &str, flatten: bool) -> Vec<Reference> {
        let Some(union) = self.receiver_type(value) else {
            return Vec::new();
        };
        let mut atomics = Vec::new();
        if flatten {
            flattened_atomics(&union, &mut atomics);
        } else {
            atomics.extend(union.types.iter().cloned());
        }
        return atomics
            .iter()
            .flat_map(|atomic| return self.items(atomic, &[member]))
            .collect();
    }
}

fn typed(references: Vec<Reference>) -> Vec<(Reference, Resolution)> {
    return references
        .into_iter()
        .map(|reference| return (reference, Resolution::Typed))
        .collect();
}

fn joined(unions: Vec<&TUnion>, codebase: &CodebaseMetadata) -> Option<TUnion> {
    return unions
        .into_iter()
        .fold(None, |joined: Option<TUnion>, union| {
            return Some(add_optional_union_type(
                union.clone(),
                joined.as_ref(),
                codebase,
            ));
        });
}

enum Flattened {
    Unknown,
    Empty,
    Values(TUnion),
}

#[derive(Default)]
struct Handlers {
    named: Vec<String>,
    objects: Vec<String>,
    explicit: Vec<(String, String)>,
    open: bool,
}
