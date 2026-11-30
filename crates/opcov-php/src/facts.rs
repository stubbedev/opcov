use std::borrow::Cow;
use std::collections::BTreeSet;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::assertion::Assertion;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::atomic::scalar::class_like_string::TClassLikeString;
use mago_codex::ttype::expander::{StaticClassType, TypeExpansionOptions, expand_union};
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{add_optional_union_type, get_mixed};
use mago_codex::visibility::Visibility;
use mago_span::Span;
use mago_word::{Word, ascii_lowercase_word, word};

use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::Forwards;
use crate::sites::{
    Callable, Callee, Calling, ClassReference, Conversion, Enclosing, FirstArgument, Holder, Link,
    Name, Position, Receiver, Site, Usage,
};
use crate::syntax::{Callback, Slot, callback, parameter_name};
use crate::target::{Kind, Resolution};
use crate::types::{
    Classes, Dispatch, Reading, USING_CLASS, USING_PARENT, classes_of, literal_strings,
};

const BUILDER: &str = "Illuminate\\Database\\Eloquent\\Builder";
const RELATION: &str = "Illuminate\\Database\\Eloquent\\Relations\\Relation";
const MODEL: &str = "Illuminate\\Database\\Eloquent\\Model";
const BUILDER_TEMPLATE: &str = "TModel";
const RELATION_TEMPLATE: &str = "TRelatedModel";
pub(crate) const NEW: &str = "new";
const CLOSURE: &str = "Closure";
const INVOKE: &str = "__invoke";
const TO_STRING: &str = "__toString";
const JSON_SERIALIZE: &str = "jsonSerialize";
const CONSTRUCTOR: &str = "__construct";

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

fn visible(
    hierarchy: Hierarchy<'_>,
    scope: Option<&str>,
    declaring: &str,
    visibility: Visibility,
) -> bool {
    return match visibility {
        Visibility::Public => true,
        Visibility::Private => hierarchy.sees(scope, &Access::Private(declaring.to_owned())),
        Visibility::Protected => scope.is_some_and(|scope| {
            return hierarchy.is(scope, declaring)
                || hierarchy.is(declaring, scope)
                || hierarchy.is_trait(declaring) && hierarchy.uses_trait(scope, declaring);
        }),
    };
}

pub(crate) fn serves(
    hierarchy: Hierarchy<'_>,
    magic: Magic,
    class: &str,
    member: &str,
    scope: Option<&str>,
) -> bool {
    let codebase = hierarchy.codebase();
    if magic.kind() == Kind::Method {
        let Some(declaring) =
            codebase.get_declaring_method_class(class.as_bytes(), member.as_bytes())
        else {
            return false;
        };
        let lowered = ascii_lowercase_word(member.as_bytes());
        let pseudo = codebase
            .get_class_like(declaring.as_bytes())
            .is_some_and(|metadata| {
                return metadata.pseudo_methods.contains(&lowered)
                    || metadata.static_pseudo_methods.contains(&lowered);
            });
        return codebase
            .get_method(declaring.as_bytes(), member.as_bytes())
            .filter(|method| return !pseudo && !method.flags.is_magic_method())
            .and_then(|method| return method.method_metadata.as_ref())
            .is_some_and(|method| {
                return visible(hierarchy, scope, &declaring.to_string(), method.visibility);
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
            return visible(hierarchy, scope, &declaring.to_string(), visibility);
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

fn accepts(function: &FunctionLikeMetadata, slot: &Slot) -> Option<Acceptance> {
    let parameter = function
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
        .map(|(_, parameter)| return parameter)?;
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

fn json_atomics(union: &TUnion, found: &mut Vec<TAtomic>) {
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Array(TArray::List(list)) => {
                json_atomics(&list.element_type, found);
                for (_, element) in list
                    .known_elements
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    json_atomics(element, found);
                }
            }
            TAtomic::Array(TArray::Keyed(keyed)) => {
                if let Some((_, value)) = &keyed.parameters {
                    json_atomics(value, found);
                }
                for (_, item) in keyed
                    .known_items
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    json_atomics(item, found);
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
pub(crate) enum Reference {
    Function {
        candidates: Vec<String>,
        names: Vec<String>,
    },
    Constant {
        candidates: Vec<String>,
    },
    Method {
        member: String,
        receivers: Classes,
        query: Classes,
        names: Vec<String>,
    },
    Static {
        member: String,
        receivers: Classes,
        dispatch: Dispatch,
        names: Vec<String>,
    },
    New {
        classes: Classes,
        dispatch: Dispatch,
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
            | Self::Property { member, .. } => vec![member.to_ascii_lowercase()],
            Self::New { .. } => vec![NEW.to_owned()],
            Self::Magic { magic, .. } => vec![magic.method().to_ascii_lowercase()],
            Self::Any { .. } => Vec::new(),
        };
    }

    const fn names_any(&self) -> bool {
        return matches!(self, Self::Any { .. });
    }
}

impl Reference {
    pub(crate) fn for_copy(&self, user: &str, parent: Option<&str>) -> Self {
        let copy = |classes: &Classes| return classes.for_copy(user, parent);
        return match self {
            Self::Function { .. } | Self::Constant { .. } => self.clone(),
            Self::Method {
                member,
                receivers,
                query,
                names,
            } => Self::Method {
                member: member.clone(),
                receivers: copy(receivers),
                query: copy(query),
                names: names.clone(),
            },
            Self::Static {
                member,
                receivers,
                dispatch,
                names,
            } => Self::Static {
                member: member.clone(),
                receivers: copy(receivers),
                dispatch: *dispatch,
                names: names.clone(),
            },
            Self::New { classes, dispatch } => Self::New {
                classes: copy(classes),
                dispatch: *dispatch,
            },
            Self::ClassConstant {
                member,
                classes,
                dispatch,
            } => Self::ClassConstant {
                member: member.clone(),
                classes: copy(classes),
                dispatch: *dispatch,
            },
            Self::Property {
                member,
                receivers,
                dispatch,
            } => Self::Property {
                member: member.clone(),
                receivers: copy(receivers),
                dispatch: *dispatch,
            },
            Self::Any {
                kind,
                receivers,
                dispatch,
            } => Self::Any {
                kind: *kind,
                receivers: copy(receivers),
                dispatch: *dispatch,
            },
            Self::Magic {
                magic,
                member,
                receivers,
                dispatch,
            } => Self::Magic {
                magic: *magic,
                member: member.clone(),
                receivers: copy(receivers),
                dispatch: *dispatch,
            },
        };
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
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub(crate) struct Sited {
    pub(crate) resolved: Vec<Resolved>,
    pub(crate) scopes: Vec<String>,
    pub(crate) copies: Vec<Vec<TraitCopy>>,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub(crate) struct FileFacts {
    sited: Sited,
    pub(crate) names: BTreeSet<String>,
    names_any: bool,
    pub(crate) untyped: Option<String>,
}

impl FileFacts {
    pub(crate) fn new(sited: Sited, untyped: Option<String>) -> Self {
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
        };
    }

    pub(crate) fn scope_of(&self, entry: &Resolved) -> Option<&str> {
        return entry
            .scope
            .and_then(|index| return self.sited.scopes.get(index))
            .map(String::as_str);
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

pub(crate) struct Resolver<'a> {
    pub(crate) hierarchy: Hierarchy<'a>,
    pub(crate) artifacts: Option<&'a AnalysisArtifacts>,
    pub(crate) this: Option<&'a str>,
    pub(crate) forwards: &'a Forwards,
    pub(crate) users: &'a [TraitCopy],
}

impl Resolver<'_> {
    fn type_of(&self, span: &Span) -> Option<&TUnion> {
        return self.artifacts?.get_expression_type(span);
    }

    fn receiver_type(&self, receiver: &Receiver) -> Option<Cow<'_, TUnion>> {
        if let Some(recorded) = self.type_of(&receiver.span) {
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
            Link::Other => None,
        };
    }

    fn objects(&self, receiver: &Receiver) -> Classes {
        return self
            .receiver_type(receiver)
            .map_or(Classes::unknown(), |union| {
                return classes_of(&union, self.this, Reading::Objects);
            });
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

    fn classes(&self, reference: &ClassReference) -> Classes {
        return match reference {
            ClassReference::Named(name) => Classes::Known(vec![name.clone()]),
            ClassReference::Own | ClassReference::Late => {
                self.this.map_or(Classes::unknown(), |class| {
                    return Classes::Known(vec![class.to_owned()]);
                })
            }
            ClassReference::Parent(parent) => {
                parent.as_ref().map_or(Classes::unknown(), |parent| {
                    return Classes::Known(vec![parent.clone()]);
                })
            }
            ClassReference::UsersParent => self.users_parent(),
            ClassReference::Expression(span) => {
                self.type_of(span).map_or(Classes::unknown(), |union| {
                    return classes_of(union, self.this, Reading::ClassNames);
                })
            }
        };
    }

    fn names(&self, argument: Option<&FirstArgument>) -> Vec<String> {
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

    fn template_argument(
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
            for (ancestor, template) in [(BUILDER, BUILDER_TEMPLATE), (RELATION, RELATION_TEMPLATE)]
            {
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
                    return !serves(self.hierarchy, magic, class, member, self.this);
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
        let mut found = Vec::with_capacity(members.len().saturating_mul(2));
        for member in members {
            found.extend(self.magic(Magic::Call, Some(&member), &receivers, Dispatch::Late));
            found.push(Reference::Method {
                member,
                receivers: receivers.clone(),
                query: query.clone(),
                names: names.to_vec(),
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
    ) -> Vec<Reference> {
        let receivers = self.classes(class);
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
                dispatch,
                names: names.to_vec(),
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
        return found;
    }

    fn invoked(receivers: Classes) -> Option<Reference> {
        if receivers.known().is_empty() && !receivers.is_open() {
            return None;
        }
        return Some(Reference::Method {
            member: INVOKE.to_owned(),
            receivers,
            query: Classes::Known(Vec::new()),
            names: Vec::new(),
        });
    }

    fn text_callable(text: &str) -> Vec<Reference> {
        return match callback(text) {
            Callback::Function(function) => vec![Reference::Function {
                candidates: vec![function.to_owned()],
                names: Vec::new(),
            }],
            Callback::Static { class, method } => vec![Reference::Static {
                member: method.to_owned(),
                receivers: Classes::Known(vec![class.to_owned()]),
                dispatch: Dispatch::Exact,
                names: Vec::new(),
            }],
            Callback::Instance { class, method } => vec![Reference::Method {
                member: method.to_owned(),
                receivers: Classes::Known(vec![class.to_owned()]),
                query: Classes::Known(Vec::new()),
                names: Vec::new(),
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
                    names: Vec::new(),
                };
            })
            .collect();
    }

    fn value_callable(&self, value: &Receiver) -> Vec<Reference> {
        let Some(union) = self.receiver_type(value) else {
            return Self::invoked(Classes::unknown()).into_iter().collect();
        };
        let mut found: Vec<Reference> =
            Self::invoked(classes_of(&union, self.this, Reading::Objects))
                .into_iter()
                .collect();
        for atomic in union.types.iter() {
            if let Some(text) = literal_text(atomic) {
                found.extend(Self::text_callable(&text));
            } else if let TAtomic::Array(array) = atomic
                && let Some((holder, method)) = pair_elements(array)
            {
                found.extend(self.typed_pair(holder, method));
            }
        }
        return found;
    }

    fn callable(&self, callable: &Callable) -> Vec<Reference> {
        return match callable {
            Callable::Text(text) => Self::text_callable(text),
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
                                names: Vec::new(),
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
            } => self.static_calls(class, method, Calling::Class, &[]),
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
                                    .map(|metadata| return &metadata.type_union),
                            );
                        });
                certainty(std::iter::once(acceptance), false)
            }
            Position::Assigned { owner, member } => self.assigned(owner, member),
        };
    }

    fn converted(&self, value: &Receiver, conversion: Conversion) -> Option<Reference> {
        let (member, receivers) = match conversion {
            Conversion::Text => (TO_STRING, self.objects(value)),
            Conversion::Json => (
                JSON_SERIALIZE,
                self.receiver_type(value)
                    .map_or(Classes::unknown(), |union| {
                        let mut atomics = Vec::new();
                        json_atomics(&union, &mut atomics);
                        return classes_of(&TUnion::from_vec(atomics), self.this, Reading::Objects);
                    }),
            ),
        };
        if receivers.known().is_empty() && !receivers.is_open() {
            return None;
        }
        return Some(Reference::Method {
            member: member.to_owned(),
            receivers,
            query: Classes::Known(Vec::new()),
            names: Vec::new(),
        });
    }

    pub(crate) fn resolve(&self, site: &Site) -> Vec<(Reference, Resolution)> {
        let typed = |references: Vec<Reference>| -> Vec<(Reference, Resolution)> {
            return references
                .into_iter()
                .map(|reference| return (reference, Resolution::Typed))
                .collect();
        };
        return match site {
            Site::Call {
                callee: Callee::Function(candidates),
                first_argument,
            } => typed(vec![Reference::Function {
                candidates: candidates.clone(),
                names: self.names(first_argument.as_ref()),
            }]),
            Site::Call {
                callee: Callee::Method { receiver, member },
                first_argument,
            } => typed(self.instance_calls(receiver, member, &self.names(first_argument.as_ref()))),
            Site::Call {
                callee:
                    Callee::Static {
                        class,
                        member,
                        calling,
                    },
                first_argument,
            } => typed(self.static_calls(
                class,
                member,
                *calling,
                &self.names(first_argument.as_ref()),
            )),
            Site::Call {
                callee: Callee::New(class),
                ..
            } => typed(vec![Reference::New {
                classes: self.classes(class),
                dispatch: class.dispatch(),
            }]),
            Site::Constant { candidates } => typed(vec![Reference::Constant {
                candidates: candidates.clone(),
            }]),
            Site::ClassConstant { class, member } => {
                let classes = self.classes(class);
                let dispatch = class.dispatch();
                typed(
                    self.named_members(member, Kind::Constant, &classes, dispatch, |member| {
                        return Reference::ClassConstant {
                            member,
                            classes: classes.clone(),
                            dispatch,
                        };
                    }),
                )
            }
            Site::Property {
                receiver,
                member,
                usage,
            } => typed(self.property(receiver, member, *usage)),
            Site::StaticProperty { class, member } => {
                let receivers = self.classes(class);
                let dispatch = class.dispatch();
                typed(
                    self.named_members(member, Kind::Property, &receivers, dispatch, |member| {
                        return Reference::Property {
                            member,
                            receivers: receivers.clone(),
                            dispatch,
                        };
                    }),
                )
            }
            Site::Callable { position, callable } => {
                let Some(certainty) = self.position(position) else {
                    return Vec::new();
                };
                self.callable(callable)
                    .into_iter()
                    .map(|reference| return (reference, certainty))
                    .collect()
            }
            Site::Converted { value, conversion } => {
                typed(self.converted(value, *conversion).into_iter().collect())
            }
        };
    }
}
