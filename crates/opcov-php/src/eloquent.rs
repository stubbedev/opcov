mod implied;
mod naming;

use std::collections::{BTreeMap, BTreeSet};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::attribute::{AttributeArgumentMetadata, AttributeMetadata};
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;
use mago_word::{ascii_lowercase_word, word};

use crate::types::{literal_strings, union_of};

pub(crate) use implied::{INSTANTIATED, Implied, Key, Path, SERIALIZED, UNKNOWN_NAME, Use};
pub(crate) use naming::{RELATION_DEFINITIONS, factory_relation, reads_arguments};

pub(crate) const MODEL: &str = "Illuminate\\Database\\Eloquent\\Model";
pub(crate) const BUILDER: &str = "Illuminate\\Database\\Eloquent\\Builder";
pub(crate) const COLLECTION: &str = "Illuminate\\Database\\Eloquent\\Collection";
pub(crate) const QUERY_BUILDER: &str = "Illuminate\\Database\\Query\\Builder";
pub(crate) const RELATION: &str = "Illuminate\\Database\\Eloquent\\Relations\\Relation";
pub(crate) const NEW_QUERY: &str = "newQuery";
pub(crate) const MODEL_TEMPLATE: &str = "TModel";
pub(crate) const RELATED_TEMPLATE: &str = "TRelatedModel";
pub(crate) const FACTORY: &str = "Illuminate\\Database\\Eloquent\\Factories\\Factory";
pub(crate) const ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Casts\\Attribute";
const USE_MODEL: &str = "Illuminate\\Database\\Eloquent\\Factories\\Attributes\\UseModel";
const FACTORY_MODEL: &str = "$model";
const SEPARATORS: [char; 2] = ['-', '_'];
pub(crate) const RETRIEVING: [&str; 32] = [
    "all",
    "get",
    "first",
    "firstOrFail",
    "firstOr",
    "firstWhere",
    "firstOrNew",
    "firstOrCreate",
    "updateOrCreate",
    "createOrFirst",
    "find",
    "findOrFail",
    "findOr",
    "findMany",
    "findSole",
    "findOrNew",
    "sole",
    "cursor",
    "lazy",
    "lazyById",
    "lazyByIdDesc",
    "chunk",
    "chunkById",
    "chunkByIdDesc",
    "chunkMap",
    "each",
    "eachById",
    "paginate",
    "simplePaginate",
    "cursorPaginate",
    "getModels",
    "getResults",
];

pub(crate) const EXECUTING: [&str; 33] = [
    "pluck",
    "value",
    "soleValue",
    "valueOrFail",
    "aggregate",
    "average",
    "avg",
    "count",
    "dd",
    "ddRawSql",
    "doesntExist",
    "doesntExistOr",
    "dump",
    "dumpRawSql",
    "exists",
    "existsOr",
    "explain",
    "implode",
    "max",
    "min",
    "numericAggregate",
    "rawValue",
    "sum",
    "toSql",
    "toRawSql",
    "update",
    "delete",
    "forceDelete",
    "increment",
    "decrement",
    "incrementEach",
    "decrementEach",
    "toBase",
];

const SCOPE_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Scope";
const SCOPE_PREFIX: &str = "scope";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Declared {
    Prefixed,
    Attributed,
}

pub(crate) struct Scope {
    pub(crate) name: String,
    pub(crate) declared: Declared,
}

pub(crate) fn scope(function: &FunctionLikeMetadata) -> Option<Scope> {
    let original = function.original_name.to_string();
    if function.attributes.iter().any(|attribute| {
        return attribute
            .name
            .as_bytes()
            .eq_ignore_ascii_case(SCOPE_ATTRIBUTE.as_bytes());
    }) {
        return Some(Scope {
            name: original,
            declared: Declared::Attributed,
        });
    }
    return Some(Scope {
        name: lowered_first(original.strip_prefix(SCOPE_PREFIX)?)?,
        declared: Declared::Prefixed,
    });
}

pub(crate) fn lowered_first(text: &str) -> Option<String> {
    let mut characters = text.chars();
    let first = characters.next()?;
    return Some(first.to_lowercase().chain(characters).collect());
}

fn words(text: &str) -> impl Iterator<Item = &str> {
    return text
        .split(|character: char| {
            return SEPARATORS.contains(&character) || character.is_whitespace();
        })
        .filter(|word| return !word.is_empty());
}

pub(crate) fn studly(text: &str) -> String {
    return words(text)
        .map(|word| {
            let mut characters = word.chars();
            return characters.next().map_or_else(String::new, |first| {
                return first.to_uppercase().chain(characters).collect();
            });
        })
        .collect();
}

pub(crate) fn camel(text: &str) -> String {
    let studly = studly(text);
    let mut characters = studly.chars();
    return characters.next().map_or_else(String::new, |first| {
        return first.to_lowercase().chain(characters).collect();
    });
}

pub(crate) fn folded(text: &str) -> String {
    return words(text).collect::<String>().to_ascii_lowercase();
}

pub(crate) fn snake(name: &str) -> String {
    if name
        .chars()
        .all(|character| return character.is_ascii_lowercase())
    {
        return name.to_owned();
    }
    let mut snake = String::with_capacity(name.len().saturating_mul(2));
    for (position, character) in name
        .chars()
        .filter(|character| return !character.is_whitespace())
        .enumerate()
    {
        if position > 0 && character.is_ascii_uppercase() {
            snake.push('_');
        }
        snake.push(character.to_ascii_lowercase());
    }
    return snake;
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Lookup {
    ClassesAndTraits,
    Classes,
}

pub(crate) fn class_attribute<'m>(
    codebase: &'m CodebaseMetadata,
    class: &str,
    attribute: &str,
    lookup: Lookup,
) -> Option<&'m AttributeMetadata> {
    let mut current = codebase.get_class_like(class.as_bytes());
    while let Some(found) = current {
        let used: Vec<_> = match lookup {
            Lookup::ClassesAndTraits => found.direct_trait_names().collect(),
            Lookup::Classes => Vec::new(),
        };
        let attributes = found.attributes.iter().chain(
            used.into_iter()
                .filter_map(|name| return codebase.get_class_like(name.as_bytes()))
                .flat_map(|used| return used.attributes.iter()),
        );
        if let Some(attribute) = attributes.into_iter().find(|found| {
            return found
                .name
                .as_bytes()
                .eq_ignore_ascii_case(attribute.as_bytes());
        }) {
            return Some(attribute);
        }
        current = found
            .direct_parent_class
            .and_then(|parent| return codebase.get_class_like(parent.as_bytes()));
    }
    return None;
}

pub(crate) fn attribute_argument<'a>(
    attribute: &'a AttributeMetadata,
    position: usize,
    parameter: Option<&[u8]>,
) -> Option<&'a AttributeArgumentMetadata> {
    let named = attribute.arguments.iter().find(|argument| {
        return argument.name.is_some_and(|name| {
            return parameter.is_some_and(|parameter| return name.as_bytes() == parameter);
        });
    });
    let positional = attribute
        .arguments
        .iter()
        .take_while(|argument| return argument.name.is_none())
        .nth(position);
    return named.or(positional);
}

pub(crate) fn listed_strings(union: &TUnion) -> Vec<String> {
    let mut found = literal_strings(union);
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Array(TArray::List(list)) => {
                found.extend(listed_strings(&list.element_type));
                for (_, value) in list
                    .known_elements
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    found.extend(listed_strings(value));
                }
            }
            TAtomic::Array(TArray::Keyed(keyed)) => {
                for (_, value) in keyed
                    .known_items
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    found.extend(listed_strings(value));
                }
            }
            _ => {}
        }
    }
    return found;
}

pub(crate) fn property_default<'m>(
    codebase: &'m CodebaseMetadata,
    class: &str,
    property: &str,
) -> Option<&'m TUnion> {
    return codebase
        .get_declaring_property(class.as_bytes(), property.as_bytes())
        .and_then(|declared| return declared.default_type_metadata.as_ref())
        .map(|default| return &default.type_union);
}

pub(crate) fn factory_model(codebase: &CodebaseMetadata, factory: &str) -> Option<String> {
    let attributed = class_attribute(codebase, factory, USE_MODEL, Lookup::Classes)
        .and_then(|attribute| return attribute_argument(attribute, 0, Some(b"class")))
        .and_then(|argument| return argument.value_type.as_ref())
        .map(literal_strings);
    let declared = || {
        let declaring =
            codebase.get_declaring_property_class(factory.as_bytes(), FACTORY_MODEL.as_bytes())?;
        if declaring
            .as_bytes()
            .eq_ignore_ascii_case(FACTORY.as_bytes())
        {
            return None;
        }
        return property_default(codebase, factory, FACTORY_MODEL).map(literal_strings);
    };
    let [model] = attributed.or_else(declared)?.try_into().ok()?;
    return codebase
        .get_class_like(model.as_bytes())
        .map(|found| return found.original_name.to_string());
}

fn relation_named(
    codebase: &CodebaseMetadata,
    function: &FunctionLikeMetadata,
) -> Option<TNamedObject> {
    let returned = function
        .return_type_metadata
        .as_ref()
        .or(function.return_type_declaration_metadata.as_ref())?;
    return returned.type_union.types.iter().find_map(|atomic| {
        return match atomic {
            TAtomic::Object(TObject::Named(named))
                if codebase.is_instance_of(named.name.as_bytes(), RELATION.as_bytes()) =>
            {
                Some(named.clone())
            }
            _ => None,
        };
    });
}

pub(crate) fn relation_of(
    codebase: &CodebaseMetadata,
    function: &FunctionLikeMetadata,
) -> Option<(TNamedObject, TUnion)> {
    let relation = relation_named(codebase, function)?;
    let class = codebase.get_class_like(relation.name.as_bytes())?;
    let position = class
        .template_types
        .get_index_of(&word(RELATED_TEMPLATE.as_bytes()))?;
    let related = relation.get_type_parameters()?.get(position).cloned()?;
    return Some((relation, related));
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Relationship {
    Typed(Vec<String>),
    Possible,
    Not,
}

pub(crate) fn relationship(
    codebase: &CodebaseMetadata,
    function: &FunctionLikeMetadata,
) -> Relationship {
    if let Some((_, related)) = relation_of(codebase, function) {
        let models: Vec<String> = related
            .types
            .iter()
            .filter_map(|atomic| {
                return match atomic {
                    TAtomic::Object(TObject::Named(named)) => Some(named.name.to_string()),
                    _ => None,
                };
            })
            .filter(|name| return !name.eq_ignore_ascii_case(MODEL))
            .collect();
        return Relationship::Typed(models);
    }
    if relation_named(codebase, function).is_some() {
        return Relationship::Typed(Vec::new());
    }
    let framework = codebase
        .get_declaring_method_class(MODEL.as_bytes(), function.original_name.as_bytes())
        .is_some();
    let returns = function.return_type_metadata.is_some()
        || function.return_type_declaration_metadata.is_some();
    let required = function
        .parameters
        .iter()
        .any(|parameter| return !parameter.flags.has_default() && !parameter.flags.is_variadic());
    if framework || returns || required {
        return Relationship::Not;
    }
    return Relationship::Possible;
}

pub(crate) fn related(codebase: &CodebaseMetadata, model: &str, relation: &str) -> Relationship {
    return codebase
        .get_declaring_method(model.as_bytes(), relation.as_bytes())
        .map_or(Relationship::Not, |function| {
            return relationship(codebase, function);
        });
}

pub(crate) fn relations_of<'m>(
    codebase: &'m CodebaseMetadata,
    model: &str,
) -> Vec<&'m FunctionLikeMetadata> {
    let Some(class) = codebase.get_class_like(model.as_bytes()) else {
        return Vec::new();
    };
    let mut methods: Vec<&FunctionLikeMetadata> = class
        .declaring_method_ids
        .values()
        .filter_map(|id| return codebase.get_method_by_id(id))
        .filter(|function| return relationship(codebase, function) != Relationship::Not)
        .collect();
    methods.sort_by_key(|function| return function.name);
    return methods;
}

pub(crate) fn key(name: &str) -> mago_word::Word {
    return ascii_lowercase_word(name.as_bytes());
}

const CASTS: &str = "$casts";
const APPENDS: &str = "$appends";
const APPENDS_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Appends";
const CASTABLE: &str = "Illuminate\\Contracts\\Database\\Eloquent\\Castable";
const CAST_USING: &str = "castUsing";
const CAST_ARGUMENTS: char = ':';
const CAST_ARGUMENT_SEPARATOR: &str = ",";

fn written_cast(union: &TUnion) -> Option<String> {
    if let [cast] = literal_strings(union).as_slice() {
        return Some(cast.clone());
    }
    let [TAtomic::Array(TArray::List(list))] = union.types.as_ref() else {
        return None;
    };
    let parts: Option<Vec<String>> = list
        .known_elements
        .iter()
        .flat_map(|known| return known.values())
        .map(|(_, part)| {
            let [part] = literal_strings(part).try_into().ok()?;
            return Some(part);
        })
        .collect();
    let parts = parts?;
    let (first, rest) = parts.split_first()?;
    if rest.is_empty() {
        return Some(first.clone());
    }
    return Some(format!(
        "{first}{CAST_ARGUMENTS}{}",
        rest.join(CAST_ARGUMENT_SEPARATOR)
    ));
}

pub(crate) fn casts_of(codebase: &CodebaseMetadata, model: &str) -> Vec<(String, String)> {
    let Some(default) = cast_table(codebase, model).table else {
        return Vec::new();
    };
    let mut casts = Vec::new();
    for atomic in default.types.iter() {
        let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
            continue;
        };
        for (key, (_, value)) in keyed
            .known_items
            .iter()
            .flat_map(|known| return known.iter())
        {
            let mago_codex::ttype::atomic::array::key::ArrayKey::String(key) = key else {
                continue;
            };
            if let Some(cast) = written_cast(value) {
                casts.push((key.to_string(), cast));
            }
        }
    }
    return casts;
}

pub(crate) fn caster_classes(codebase: &CodebaseMetadata, cast: &str) -> Vec<String> {
    let class = cast.split(CAST_ARGUMENTS).next().unwrap_or(cast);
    let Some(found) = codebase.get_class_like(class.as_bytes()) else {
        return Vec::new();
    };
    let name = found.original_name.to_string();
    if !codebase.class_implements(class.as_bytes(), CASTABLE.as_bytes()) {
        return vec![name];
    }
    let mut casters = vec![name];
    let returned = codebase
        .get_declaring_method(class.as_bytes(), CAST_USING.as_bytes())
        .and_then(|function| {
            return function
                .return_type_metadata
                .as_ref()
                .or(function.return_type_declaration_metadata.as_ref());
        });
    for atomic in returned
        .iter()
        .flat_map(|returned| return returned.type_union.types.iter())
    {
        use mago_codex::ttype::atomic::scalar::TScalar;
        use mago_codex::ttype::atomic::scalar::class_like_string::TClassLikeString;
        let caster = match atomic {
            TAtomic::Object(TObject::Named(named)) => Some(named.name.to_string()),
            TAtomic::Scalar(TScalar::ClassLikeString(TClassLikeString::Literal { value })) => {
                Some(value.to_string())
            }
            TAtomic::Scalar(TScalar::ClassLikeString(
                TClassLikeString::OfType { constraint, .. }
                | TClassLikeString::Generic { constraint, .. },
            )) => match constraint.as_ref() {
                TAtomic::Object(TObject::Named(named)) => Some(named.name.to_string()),
                _ => None,
            },
            _ => None,
        };
        casters.extend(caster);
    }
    return casters;
}

pub(crate) fn appends_of(codebase: &CodebaseMetadata, model: &str) -> Vec<String> {
    let mut appends =
        property_default(codebase, model, APPENDS).map_or_else(Vec::new, listed_strings);
    if let Some(attribute) = class_attribute(codebase, model, APPENDS_ATTRIBUTE, Lookup::Classes) {
        for argument in &attribute.arguments {
            appends.extend(
                argument
                    .value_type
                    .as_ref()
                    .map_or_else(Vec::new, listed_strings),
            );
        }
    }
    return appends;
}

pub(crate) const MAKING: [&str; 11] = [
    "raw",
    "make",
    "makeOne",
    "makeMany",
    "create",
    "createOne",
    "createOneQuietly",
    "createMany",
    "createManyQuietly",
    "createQuietly",
    "lazy",
];
const FACTORY_METHOD: &str = "factory";

pub(crate) fn model_factories(codebase: &CodebaseMetadata, model: &str) -> Vec<String> {
    let Some(function) = codebase.get_declaring_method(model.as_bytes(), FACTORY_METHOD.as_bytes())
    else {
        return Vec::new();
    };
    let returned = function
        .return_type_metadata
        .as_ref()
        .or(function.return_type_declaration_metadata.as_ref());
    return returned
        .iter()
        .flat_map(|returned| return returned.type_union.types.iter())
        .filter_map(|atomic| {
            return match atomic {
                TAtomic::Object(TObject::Named(named))
                    if !named
                        .name
                        .as_bytes()
                        .eq_ignore_ascii_case(FACTORY.as_bytes())
                        && codebase.is_instance_of(named.name.as_bytes(), FACTORY.as_bytes()) =>
                {
                    Some(named.name.to_string())
                }
                _ => None,
            };
        })
        .collect();
}

const CASTS_METHOD: &str = "casts";
const HAS_ATTRIBUTES: &str = "Illuminate\\Database\\Eloquent\\Concerns\\HasAttributes";

pub(crate) struct CastTable {
    pub(crate) table: Option<TUnion>,
    pub(crate) complete: bool,
}

fn sealed(union: &TUnion) -> bool {
    return union.types.iter().all(|atomic| {
        return matches!(atomic, TAtomic::Array(TArray::Keyed(keyed)) if keyed.parameters.is_none());
    });
}

fn merged_tables(property: Option<&TUnion>, method: &TUnion) -> Option<TUnion> {
    let empty = mago_codex::ttype::atomic::array::keyed::TKeyedArray::new();
    let assigned: Vec<&mago_codex::ttype::atomic::array::keyed::TKeyedArray> = property
        .into_iter()
        .flat_map(|union| return union.types.iter())
        .filter_map(|atomic| {
            return match atomic {
                TAtomic::Array(TArray::Keyed(keyed)) => Some(keyed),
                _ => None,
            };
        })
        .collect();
    let assigned = if assigned.is_empty() {
        vec![&empty]
    } else {
        assigned
    };
    let mut merged = Vec::new();
    for base in assigned {
        for atomic in method.types.iter() {
            let TAtomic::Array(TArray::Keyed(returned)) = atomic else {
                continue;
            };
            let mut items = base.known_items.as_deref().cloned().unwrap_or_default();
            items.extend(returned.known_items.as_deref().cloned().unwrap_or_default());
            let mut combined = mago_codex::ttype::atomic::array::keyed::TKeyedArray::new();
            combined.known_items = Some(std::sync::Arc::new(items));
            merged.push(TAtomic::Array(TArray::Keyed(combined)));
        }
    }
    return union_of(merged);
}

pub(crate) fn cast_table(codebase: &CodebaseMetadata, model: &str) -> CastTable {
    let property = property_default(codebase, model, CASTS);
    let framework = codebase
        .get_declaring_method_class(model.as_bytes(), CASTS_METHOD.as_bytes())
        .is_none_or(|declaring| {
            return [MODEL, HAS_ATTRIBUTES].iter().any(|framework| {
                return declaring
                    .as_bytes()
                    .eq_ignore_ascii_case(framework.as_bytes());
            });
        });
    if framework {
        return CastTable {
            table: property.cloned(),
            complete: true,
        };
    }
    let returned = codebase
        .get_declaring_method(model.as_bytes(), CASTS_METHOD.as_bytes())
        .and_then(|method| return method.return_type_metadata.as_ref())
        .map(|returned| return &returned.type_union)
        .filter(|returned| return !returned.types.is_empty() && sealed(returned));
    return returned.map_or_else(
        || {
            return CastTable {
                table: property.cloned(),
                complete: false,
            };
        },
        |returned| {
            return CastTable {
                table: merged_tables(property, returned),
                complete: true,
            };
        },
    );
}

fn named_in(union: &TUnion, into: &mut Vec<String>) {
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Object(TObject::Named(named)) => {
                if !named.is_this && !named.is_static {
                    into.push(named.name.to_string().to_ascii_lowercase());
                }
                for parameter in named.get_type_parameters().into_iter().flatten() {
                    named_in(parameter, into);
                }
            }
            TAtomic::Array(TArray::List(list)) => named_in(&list.element_type, into),
            TAtomic::Array(TArray::Keyed(keyed)) => {
                if let Some((_, value)) = &keyed.parameters {
                    named_in(value, into);
                }
                for (_, value) in keyed
                    .known_items
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    named_in(value, into);
                }
            }
            _ => {}
        }
    }
}

fn yielded(
    codebase: &CodebaseMetadata,
    class: &mago_codex::metadata::class_like::ClassLikeMetadata,
) -> Vec<String> {
    let mut found = Vec::new();
    let mut ids: Vec<_> = class.declaring_method_ids.values().collect();
    ids.sort_by_key(|id| return (id.get_class_name(), id.get_method_name()));
    for id in ids {
        if let Some(returned) = codebase
            .get_method_by_id(id)
            .and_then(|function| return function.return_type_metadata.as_ref())
        {
            named_in(&returned.type_union, &mut found);
        }
    }
    let mut properties: Vec<_> = class
        .properties
        .values()
        .chain(class.magic_properties.values())
        .collect();
    properties.sort_by_key(|property| return property.name.0);
    for property in properties {
        if let Some(declared) = &property.type_metadata {
            named_in(&declared.type_union, &mut found);
        }
    }
    found.sort();
    found.dedup();
    return found;
}

fn expanded(codebase: &CodebaseMetadata, seed: &str) -> Vec<String> {
    let mut found = vec![seed.to_ascii_lowercase()];
    found.extend(
        codebase
            .all_class_like_descendants
            .get(&key(seed))
            .into_iter()
            .flatten()
            .map(|class| return class.to_string()),
    );
    if codebase.trait_exists(seed.as_bytes()) {
        found.extend(
            crate::laravel::models(codebase)
                .into_iter()
                .filter(|model| return codebase.class_uses_trait(model.as_bytes(), seed.as_bytes()))
                .map(|model| return model.to_ascii_lowercase()),
        );
    }
    if let Some(class) = codebase.get_class_like(seed.as_bytes()) {
        let lineage = std::iter::once(&class.name).chain(class.all_parent_classes.iter());
        for ancestor in lineage
            .filter_map(|name| return codebase.get_class_like(name.as_bytes()))
            .filter(|ancestor| {
                return !ancestor
                    .original_name
                    .as_bytes()
                    .eq_ignore_ascii_case(MODEL.as_bytes());
            })
        {
            let mut used: Vec<String> = ancestor
                .used_traits
                .iter()
                .filter(|used| return !codebase.class_uses_trait(MODEL.as_bytes(), used.as_bytes()))
                .map(|used| return used.to_string())
                .collect();
            used.sort();
            found.extend(used);
        }
        for method in [NEW_QUERY, "newCollection", "factory"] {
            if let Some(returned) = codebase
                .get_declaring_method(seed.as_bytes(), method.as_bytes())
                .and_then(|function| return function.return_type_metadata.as_ref())
            {
                named_in(&returned.type_union, &mut found);
            }
        }
    }
    let generic = [MODEL, BUILDER, COLLECTION, FACTORY, QUERY_BUILDER].map(str::to_ascii_lowercase);
    return found
        .into_iter()
        .map(|class| return class.to_ascii_lowercase())
        .filter(|class| return !generic.contains(class))
        .collect();
}

pub(crate) fn reaching(codebase: &CodebaseMetadata, seeds: &[String]) -> BTreeSet<String> {
    let mut reached: BTreeSet<String> = BTreeSet::new();
    let mut pending: Vec<String> = seeds
        .iter()
        .flat_map(|seed| return expanded(codebase, seed))
        .collect();
    if pending.is_empty() {
        return reached;
    }
    let mut yielding: BTreeMap<String, Vec<String>> = BTreeMap::new();
    let mut classes: Vec<_> = codebase.class_likes.values().collect();
    classes.sort_by_key(|class| return class.name);
    for class in classes {
        for target in yielded(codebase, class) {
            yielding
                .entry(target)
                .or_default()
                .push(class.name.to_string());
        }
    }
    while let Some(class) = pending.pop() {
        if !reached.insert(class.clone()) {
            continue;
        }
        pending.extend(yielding.get(&class).into_iter().flatten().cloned());
        if codebase.trait_exists(class.as_bytes()) {
            continue;
        }
        pending.extend(
            codebase
                .all_class_like_descendants
                .get(&key(&class))
                .into_iter()
                .flatten()
                .map(|descendant| return descendant.to_string()),
        );
    }
    return reached;
}
