use std::collections::BTreeMap;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::get_mixed;
use mago_codex::ttype::union::TUnion;
use mago_codex::visibility::Visibility;
use mago_word::Word;

use super::super::members::{Binding, declared_return, object};
use super::super::values::{Key, Value, of_type};
use super::MODEL;
use super::casts::{AS_DATE_TIME, Typing, model_method, typed};
use crate::eloquent::{Lookup, attribute_argument, cast_table, class_attribute, snake};

const HAS_TIMESTAMPS: &[u8] = b"Illuminate\\Database\\Eloquent\\Concerns\\HasTimestamps";
const ATTRIBUTE: &[u8] = b"Illuminate\\Database\\Eloquent\\Casts\\Attribute";
const WITHOUT_TIMESTAMPS: &str = "Illuminate\\Database\\Eloquent\\Attributes\\WithoutTimestamps";
const TABLE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Table";
const TABLE_TIMESTAMPS: &[u8] = b"timestamps";
const TABLE_TIMESTAMPS_POSITION: usize = 4;
const TIMESTAMPS_PROPERTY: &[u8] = b"$timestamps";
const TIMESTAMP_COLUMNS: [(&[u8], &[u8]); 2] = [
    (b"getCreatedAtColumn", b"CREATED_AT"),
    (b"getUpdatedAtColumn", b"UPDATED_AT"),
];
const MUTATOR_PREFIX: &str = "get";
const MUTATOR_SUFFIX: &str = "Attribute";

enum Casts {
    Known(BTreeMap<String, Typing>),
    Open(Vec<String>),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Attribute {
    Raw,
    Typed(TUnion),
    Unknown,
}

pub(crate) fn attribute(metadata: &CodebaseMetadata, model: Word, name: &str) -> Attribute {
    let property = format!("${name}");
    if metadata
        .get_declaring_property(model.as_bytes(), property.as_bytes())
        .is_some_and(|declared| return declared.read_visibility == Visibility::Public)
    {
        return Attribute::Unknown;
    }
    if let Some((_, union)) = read(metadata, model)
        .into_iter()
        .find(|(key, _)| return key == name)
    {
        return if union.is_mixed() {
            Attribute::Unknown
        } else {
            Attribute::Typed(union)
        };
    }
    return match casts(metadata, &object(model, None)) {
        Casts::Known(_) => Attribute::Raw,
        Casts::Open(_) => Attribute::Unknown,
    };
}

pub(super) fn read(metadata: &CodebaseMetadata, model: Word) -> Vec<(String, TUnion)> {
    let mut found = typings(metadata, model);
    let ancestors: Vec<Word> = metadata
        .get_class_like(model.as_bytes())
        .into_iter()
        .flat_map(|class| return class.all_parent_classes.iter().copied())
        .collect();
    for ancestor in ancestors
        .into_iter()
        .filter(|ancestor| return !ancestor.as_bytes().eq_ignore_ascii_case(MODEL))
        .filter(|ancestor| return metadata.is_instance_of(ancestor.as_bytes(), MODEL))
    {
        for inherited in typings(metadata, ancestor).into_keys() {
            found.entry(inherited).or_insert(Typing::Untyped);
        }
    }
    return found
        .into_iter()
        .map(|(key, typing)| {
            return match typing {
                Typing::Typed(union) => (key, union),
                Typing::Untyped => (key, get_mixed()),
            };
        })
        .collect();
}

fn typings(metadata: &CodebaseMetadata, model: Word) -> BTreeMap<String, Typing> {
    let receiver = object(model, None);
    let mut found: BTreeMap<String, Typing> = BTreeMap::new();
    match casts(metadata, &receiver) {
        Casts::Known(casts) => {
            for column in date_columns(metadata, model) {
                found.insert(column, dated(metadata, &receiver));
            }
            found.extend(casts);
        }
        Casts::Open(keys) => {
            for key in keys.into_iter().chain(date_columns(metadata, model)) {
                found.insert(key, Typing::Untyped);
            }
        }
    }
    let methods = methods(metadata, model);
    for function in &methods {
        if let Some(typing) = accessor(metadata, &receiver, function) {
            let name = function.original_name.to_string();
            found.insert(snake(&name), typing.clone());
            found.insert(name, typing);
        }
    }
    for function in &methods {
        if let Some((studly, typing)) = mutator(metadata, &receiver, function) {
            found.insert(snake(&studly), typing.clone());
            found.insert(lower_first(&studly), typing);
        }
    }
    return found;
}

fn declared_by_framework(
    metadata: &CodebaseMetadata,
    model: Word,
    method: &[u8],
    frameworks: &[&[u8]],
) -> bool {
    return metadata
        .get_declaring_method_class(model.as_bytes(), method)
        .is_some_and(|declaring| {
            return frameworks
                .iter()
                .any(|framework| return declaring.as_bytes().eq_ignore_ascii_case(framework));
        });
}

fn casts(metadata: &CodebaseMetadata, receiver: &TNamedObject) -> Casts {
    let table = cast_table(metadata, &receiver.name.to_string());
    let assigned = table.table.as_ref().map(of_type);
    let alternatives: Vec<&[(Key, super::super::values::Possible)]> = assigned
        .iter()
        .flat_map(|possible| return possible.arrays())
        .collect();
    let keys: Vec<String> = alternatives
        .iter()
        .flat_map(|entries| return entries.iter())
        .filter_map(|(key, _)| {
            return match key {
                Key::Text(text) => Some(text.clone()),
                Key::Int(_) | Key::Unknown => None,
            };
        })
        .collect();
    let complete = assigned.as_ref().is_some_and(|possible| {
        return !possible.is_empty()
            && possible
                .iter()
                .all(|value| return matches!(value, Value::Array(_)))
            && alternatives
                .iter()
                .flat_map(|entries| return entries.iter())
                .all(|(key, _)| return !matches!(key, Key::Unknown));
    });
    if !complete || !table.complete {
        return Casts::Open(keys);
    }
    let mut typings = BTreeMap::new();
    for key in &keys {
        let typing = alternatives
            .iter()
            .map(|entries| {
                return entries
                    .iter()
                    .find(|(present, _)| return *present == Key::Text(key.clone()))
                    .map_or(Typing::Untyped, |(_, value)| {
                        return value
                            .iter()
                            .map(|cast| return cast_typing(metadata, receiver, cast))
                            .reduce(Typing::or)
                            .unwrap_or(Typing::Untyped);
                    });
            })
            .reduce(Typing::or)
            .unwrap_or(Typing::Untyped);
        typings.insert(key.clone(), typing);
    }
    return Casts::Known(typings);
}

fn text(value: &Value) -> Option<&str> {
    return match value {
        Value::Text(text) => Some(text),
        _ => None,
    };
}

fn cast_typing(metadata: &CodebaseMetadata, receiver: &TNamedObject, cast: &Value) -> Typing {
    let written = match cast {
        Value::Text(cast) => Some(cast.clone()),
        Value::Array(entries) => {
            let parts: Option<Vec<&str>> = entries
                .iter()
                .map(|(_, part)| {
                    let [only] = part.iter().collect::<Vec<_>>().try_into().ok()?;
                    return text(only);
                })
                .collect();
            parts.and_then(|parts| {
                return match parts.split_first() {
                    Some((only, [])) => Some((*only).to_owned()),
                    Some((first, rest)) => Some(format!("{first}:{}", rest.join(","))),
                    None => None,
                };
            })
        }
        _ => None,
    };
    return written.map_or(Typing::Untyped, |cast| {
        return typed(metadata, receiver, &cast);
    });
}

fn dated(metadata: &CodebaseMetadata, receiver: &TNamedObject) -> Typing {
    return model_method(metadata, receiver, AS_DATE_TIME)
        .or(Typing::Typed(TUnion::from_atomic(TAtomic::Null)));
}

fn literal_bool(union: &TUnion) -> Option<bool> {
    let [TAtomic::Scalar(TScalar::Bool(boolean))] = union.types.as_ref() else {
        return None;
    };
    return boolean.value;
}

fn timestamped(metadata: &CodebaseMetadata, model: Word) -> Option<bool> {
    let declared = metadata
        .get_declaring_property(model.as_bytes(), TIMESTAMPS_PROPERTY)?
        .default_type_metadata
        .as_ref()
        .and_then(|default| return literal_bool(&default.type_union))?;
    if !declared {
        return Some(false);
    }
    let class = model.to_string();
    if class_attribute(
        metadata,
        &class,
        WITHOUT_TIMESTAMPS,
        Lookup::ClassesAndTraits,
    )
    .is_some()
    {
        return Some(false);
    }
    let Some(table) = class_attribute(metadata, &class, TABLE, Lookup::ClassesAndTraits) else {
        return Some(true);
    };
    return match attribute_argument(table, TABLE_TIMESTAMPS_POSITION, Some(TABLE_TIMESTAMPS)) {
        None => Some(true),
        Some(argument) => {
            let value = argument.value_type.as_ref()?;
            if value.is_null() {
                return Some(true);
            }
            literal_bool(value)
        }
    };
}

fn date_columns(metadata: &CodebaseMetadata, model: Word) -> Vec<String> {
    if timestamped(metadata, model) != Some(true) {
        return Vec::new();
    }
    return TIMESTAMP_COLUMNS
        .iter()
        .filter(|(getter, _)| {
            return declared_by_framework(metadata, model, getter, &[MODEL, HAS_TIMESTAMPS]);
        })
        .filter_map(|(_, constant)| {
            let inferred = metadata
                .get_class_constant(model.as_bytes(), constant)?
                .inferred_type
                .as_ref()?;
            let [inferred] = inferred.types.as_ref() else {
                return None;
            };
            return match inferred {
                TAtomic::Scalar(TScalar::String(string)) => string
                    .get_known_literal_value()
                    .map(|value| return String::from_utf8_lossy(value).into_owned()),
                _ => None,
            };
        })
        .collect();
}

fn methods(metadata: &CodebaseMetadata, model: Word) -> Vec<&FunctionLikeMetadata> {
    let Some(class) = metadata.get_class_like(model.as_bytes()) else {
        return Vec::new();
    };
    let mut methods: Vec<&FunctionLikeMetadata> = class
        .declaring_method_ids
        .values()
        .filter_map(|id| return metadata.get_method_by_id(id))
        .collect();
    methods.sort_by_key(|function| return function.name);
    return methods;
}

fn bound(metadata: &CodebaseMetadata, receiver: &TNamedObject, union: &TUnion) -> Typing {
    return Typing::of(Binding::for_object(metadata, receiver.clone()).bind(metadata, union));
}

fn mutator(
    metadata: &CodebaseMetadata,
    receiver: &TNamedObject,
    function: &FunctionLikeMetadata,
) -> Option<(String, Typing)> {
    let name = function.original_name.to_string();
    let studly = name
        .strip_prefix(MUTATOR_PREFIX)?
        .strip_suffix(MUTATOR_SUFFIX)
        .filter(|studly| return !studly.is_empty())?
        .to_owned();
    let typing = declared_return(function).map_or(Typing::Untyped, |declared| {
        return bound(metadata, receiver, declared);
    });
    return Some((studly, typing));
}

fn single_attribute(union: &TUnion) -> Option<&TNamedObject> {
    let mut objects = union.types.iter().filter(|atomic| return !atomic.is_null());
    let (Some(TAtomic::Object(TObject::Named(named))), None) = (objects.next(), objects.next())
    else {
        return None;
    };
    return named
        .name
        .as_bytes()
        .eq_ignore_ascii_case(ATTRIBUTE)
        .then_some(named);
}

fn accessor(
    metadata: &CodebaseMetadata,
    receiver: &TNamedObject,
    function: &FunctionLikeMetadata,
) -> Option<Typing> {
    single_attribute(
        &function
            .return_type_declaration_metadata
            .as_ref()?
            .type_union,
    )?;
    let getter = function
        .return_type_metadata
        .as_ref()
        .and_then(|declared| return single_attribute(&declared.type_union))
        .and_then(|declared| return declared.get_type_parameters()?.first());
    return Some(getter.map_or(Typing::Untyped, |getter| {
        return bound(metadata, receiver, getter);
    }));
}

fn lower_first(name: &str) -> String {
    let mut characters = name.chars();
    return characters.next().map_or_else(String::new, |first| {
        return format!("{}{}", first.to_ascii_lowercase(), characters.as_str());
    });
}
