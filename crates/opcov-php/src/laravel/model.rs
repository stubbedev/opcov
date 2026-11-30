mod attributes;
mod casts;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::attribute::{AttributeArgumentMetadata, AttributeMetadata};
use mago_codex::metadata::flags::MetadataFlags;
use mago_codex::metadata::function_like::{FunctionLikeKind, FunctionLikeMetadata};
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::get_int;
use mago_codex::ttype::union::TUnion;
use mago_word::{Word, word};

use super::members::{
    Binding, Forwarding, Member, Members, declared_return, key, named_objects, object,
    object_union, returned_objects, static_magic,
};
use crate::types::literal_strings;

pub(super) const MODEL: &[u8] = b"Illuminate\\Database\\Eloquent\\Model";
pub(super) const ELOQUENT_BUILDER: &[u8] = b"Illuminate\\Database\\Eloquent\\Builder";
pub(super) const COLLECTION: &[u8] = b"Illuminate\\Database\\Eloquent\\Collection";
pub(super) const MODEL_TEMPLATE: &[u8] = b"TModel";
pub(super) const QUERY_BUILDER: &[u8] = b"Illuminate\\Database\\Query\\Builder";
pub(super) const RELATION: &[u8] = b"Illuminate\\Database\\Eloquent\\Relations\\Relation";
const KEY_TEMPLATE: &[u8] = b"TKey";
const SCOPE_ATTRIBUTE: &[u8] = b"Illuminate\\Database\\Eloquent\\Attributes\\Scope";
const SCOPE_PREFIX: &str = "scope";
const RELATED_TEMPLATE: &[u8] = b"TRelatedModel";
const QUERY_FACTORIES: [&[u8]; 5] = [
    b"query",
    b"newQuery",
    b"newModelQuery",
    b"newQueryWithoutScopes",
    b"newQueryWithoutRelationships",
];
const TO_MANY: [&[u8]; 5] = [
    b"Illuminate\\Database\\Eloquent\\Relations\\HasMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\BelongsToMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\MorphMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\MorphToMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\HasManyThrough",
];

#[derive(Clone, Copy)]
pub(super) enum Lookup {
    ClassesAndTraits,
    Classes,
}

#[derive(Clone, Copy)]
enum Accepts {
    Subclass,
    Any,
}

struct Choice {
    base: &'static [u8],
    factory: &'static [u8],
    helper: &'static [u8],
    attribute: &'static [u8],
    parameter: Option<&'static [u8]>,
    lookup: Lookup,
    accepts: Accepts,
    property: &'static [u8],
}

const BUILDER: Choice = Choice {
    base: ELOQUENT_BUILDER,
    factory: b"newEloquentBuilder",
    helper: b"Illuminate\\Database\\Eloquent\\HasBuilder",
    attribute: b"Illuminate\\Database\\Eloquent\\Attributes\\UseEloquentBuilder",
    parameter: Some(b"builderClass"),
    lookup: Lookup::ClassesAndTraits,
    accepts: Accepts::Subclass,
    property: b"$builder",
};

const COLLECTED: Choice = Choice {
    base: COLLECTION,
    factory: b"newCollection",
    helper: b"Illuminate\\Database\\Eloquent\\HasCollection",
    attribute: b"Illuminate\\Database\\Eloquent\\Attributes\\CollectedBy",
    parameter: None,
    lookup: Lookup::Classes,
    accepts: Accepts::Any,
    property: b"$collectionClass",
};

enum Found {
    Class(Word),
    Base,
}

pub(super) struct Model {
    pub(super) name: Word,
    pub(super) builder: TNamedObject,
}

impl Model {
    pub(super) fn of(metadata: &CodebaseMetadata, name: Word) -> Self {
        let class = chosen(metadata, name, &BUILDER);
        let builder = rebased(
            metadata,
            class,
            &[(MODEL_TEMPLATE, object_union(object(name, None)))],
        );
        return Self { name, builder };
    }

    pub(super) fn members(&self, metadata: &CodebaseMetadata) -> Members {
        let mut members = Members::new();
        let Some(class) = metadata.class_likes.get(&key(self.name.as_bytes())) else {
            return members;
        };
        let binding = Binding::for_object(metadata, self.builder.clone());
        for factory in QUERY_FACTORIES {
            let name = key(factory);
            let Some(source) = class
                .declaring_method_ids
                .get(&name)
                .and_then(|id| return metadata.get_method_by_id(id))
            else {
                continue;
            };
            let mut function = source.clone();
            function.return_type_metadata = Some(TypeMetadata::new(
                object_union(self.builder.clone()),
                source.span,
            ));
            function.return_type_declaration_metadata = None;
            members.insert(
                name,
                Member::Method {
                    name,
                    function: Box::new(function),
                },
            );
        }
        let own = class.declaring_method_ids.values().filter(|id| {
            return id
                .get_class_name()
                .as_bytes()
                .eq_ignore_ascii_case(self.name.as_bytes());
        });
        for function in own.filter_map(|id| return metadata.get_method_by_id(id)) {
            if let Some((name, value)) = relation_property(metadata, function) {
                members.insert(name, Member::Property { name, value });
            }
            if let Some((name, scope)) = scope_method(&binding, metadata, function)
                && !class.declaring_method_ids.contains_key(&name)
            {
                members.insert(
                    name,
                    Member::Method {
                        name,
                        function: Box::new(scope),
                    },
                );
            }
        }
        for (attribute, value) in attributes::read(metadata, self.name) {
            let name = word(format!("${attribute}").as_bytes());
            members.insert(name, Member::Property { name, value });
        }
        Forwarding::new(self.forwarded(), binding).add(metadata, self.name, &mut members);
        return members;
    }

    pub(super) fn forwarded(&self) -> Vec<Word> {
        return vec![self.builder.name, word(QUERY_BUILDER)];
    }
}

pub(super) fn collection_of(metadata: &CodebaseMetadata, model: Word) -> Word {
    return chosen(metadata, model, &COLLECTED);
}

pub(super) fn collection(
    metadata: &CodebaseMetadata,
    class: Word,
    key: TUnion,
    value: TUnion,
) -> TNamedObject {
    return rebased(
        metadata,
        class,
        &[(KEY_TEMPLATE, key), (MODEL_TEMPLATE, value)],
    );
}

fn rebased(
    metadata: &CodebaseMetadata,
    class: Word,
    parameters: &[(&[u8], TUnion)],
) -> TNamedObject {
    let Some(found) = metadata.class_likes.get(&key(class.as_bytes())) else {
        return object(class, None);
    };
    if found.template_types.is_empty() {
        return object(found.original_name, None);
    }
    let mapped: Option<Vec<TUnion>> = found
        .template_types
        .keys()
        .map(|template| {
            return parameters
                .iter()
                .find(|(name, _)| return template.as_bytes() == *name)
                .map(|(_, parameter)| return parameter.clone());
        })
        .collect();
    return object(found.original_name, mapped);
}

fn is(metadata: &CodebaseMetadata, class: &[u8], ancestor: &[u8]) -> bool {
    return class.eq_ignore_ascii_case(ancestor) || metadata.is_instance_of(class, ancestor);
}

fn original(metadata: &CodebaseMetadata, class: &[u8]) -> Option<Word> {
    return metadata
        .class_likes
        .get(&key(class))
        .map(|found| return found.original_name);
}

pub(super) fn literal_class(metadata: &CodebaseMetadata, union: &TUnion) -> Option<Word> {
    let [class] = literal_strings(union).try_into().ok()?;
    return original(metadata, class.as_bytes());
}

fn chosen(metadata: &CodebaseMetadata, model: Word, choice: &Choice) -> Word {
    let found = overridden(metadata, model, choice)
        .or_else(|| return attributed(metadata, model, choice))
        .or_else(|| return assigned(metadata, model, choice))
        .or_else(|| return helped(metadata, model, choice));
    return match found {
        Some(Found::Class(class)) => class,
        Some(Found::Base) | None => word(choice.base),
    };
}

fn bound_return(metadata: &CodebaseMetadata, model: Word, method: &[u8]) -> Option<TUnion> {
    let function = metadata.get_declaring_method(model.as_bytes(), method)?;
    let declared = declared_return(function)?;
    return Some(Binding::for_object(metadata, object(model, None)).bind(metadata, declared));
}

fn overridden(metadata: &CodebaseMetadata, model: Word, choice: &Choice) -> Option<Found> {
    let declaring = metadata.get_declaring_method_class(model.as_bytes(), choice.factory)?;
    if [MODEL, choice.helper]
        .iter()
        .any(|framework| return declaring.as_bytes().eq_ignore_ascii_case(framework))
    {
        return None;
    }
    let returned = bound_return(metadata, model, choice.factory);
    let class = returned.as_ref().and_then(|union| {
        return named_objects(union)
            .find(|returned| return is(metadata, returned.name.as_bytes(), choice.base))
            .and_then(|returned| return original(metadata, returned.name.as_bytes()));
    });
    return Some(class.map_or(Found::Base, Found::Class));
}

pub(super) fn class_attribute<'m>(
    metadata: &'m CodebaseMetadata,
    model: Word,
    attribute: &[u8],
    lookup: Lookup,
) -> Option<&'m AttributeMetadata> {
    let mut current = metadata.class_likes.get(&key(model.as_bytes()));
    while let Some(class) = current {
        let traits = match lookup {
            Lookup::ClassesAndTraits => class.direct_trait_names().collect(),
            Lookup::Classes => Vec::new(),
        };
        let found = class.attributes.iter().chain(
            traits
                .into_iter()
                .filter_map(|used| return metadata.class_likes.get(&key(used.as_bytes())))
                .flat_map(|used| return used.attributes.iter()),
        );
        if let Some(attribute) = found
            .into_iter()
            .find(|found| return found.name.as_bytes().eq_ignore_ascii_case(attribute))
        {
            return Some(attribute);
        }
        current = class
            .direct_parent_class
            .and_then(|parent| return metadata.class_likes.get(&key(parent.as_bytes())));
    }
    return None;
}

pub(super) fn argument<'a>(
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

fn attributed(metadata: &CodebaseMetadata, model: Word, choice: &Choice) -> Option<Found> {
    let attribute = class_attribute(metadata, model, choice.attribute, choice.lookup)?;
    let Some(value) = argument(attribute, 0, choice.parameter) else {
        return match choice.accepts {
            Accepts::Subclass => Some(Found::Base),
            Accepts::Any => None,
        };
    };
    let Some(class) = value
        .value_type
        .as_ref()
        .and_then(|value| return literal_class(metadata, value))
    else {
        return Some(Found::Base);
    };
    return match choice.accepts {
        Accepts::Subclass if !metadata.is_instance_of(class.as_bytes(), choice.base) => None,
        Accepts::Subclass | Accepts::Any => Some(Found::Class(class)),
    };
}

fn assigned(metadata: &CodebaseMetadata, model: Word, choice: &Choice) -> Option<Found> {
    let declaring = metadata.get_declaring_property_class(model.as_bytes(), choice.property)?;
    if declaring.as_bytes().eq_ignore_ascii_case(MODEL) {
        return None;
    }
    let class = metadata
        .get_declaring_property(model.as_bytes(), choice.property)
        .and_then(|property| return property.default_type_metadata.as_ref())
        .and_then(|default| return literal_class(metadata, &default.type_union));
    return Some(class.map_or(Found::Base, Found::Class));
}

fn helped(metadata: &CodebaseMetadata, model: Word, choice: &Choice) -> Option<Found> {
    let returned = bound_return(metadata, model, choice.factory)?;
    return named_objects(&returned)
        .find(|returned| {
            return !returned.name.as_bytes().eq_ignore_ascii_case(choice.base)
                && metadata.is_instance_of(returned.name.as_bytes(), choice.base);
        })
        .and_then(|returned| return original(metadata, returned.name.as_bytes()))
        .map(Found::Class);
}

fn relation_property(
    metadata: &CodebaseMetadata,
    function: &FunctionLikeMetadata,
) -> Option<(Word, TUnion)> {
    let relation = returned_objects(function)
        .find(|returned| return metadata.is_instance_of(returned.name.as_bytes(), RELATION))?;
    let class = metadata.class_likes.get(&key(relation.name.as_bytes()))?;
    let position = class.template_types.get_index_of(&word(RELATED_TEMPLATE))?;
    let related = relation.get_type_parameters()?.get(position).cloned()?;
    let many = TO_MANY
        .iter()
        .any(|ancestor| return metadata.is_instance_of(relation.name.as_bytes(), ancestor));
    let value = if many {
        let models: Vec<Word> = named_objects(&related)
            .map(|model| return model.name)
            .collect();
        let class = match models.as_slice() {
            [model] if related.types.len() == 1 => collection_of(metadata, *model),
            _ => word(COLLECTION),
        };
        object_union(collection(metadata, class, get_int(), related))
    } else {
        let mut types = related.types.to_vec();
        types.push(TAtomic::Null);
        TUnion::from_vec(types)
    };
    return Some((
        word(format!("${}", function.original_name).as_bytes()),
        value,
    ));
}

fn scope_name(function: &FunctionLikeMetadata) -> Option<String> {
    let original = function.original_name.to_string();
    if function.attributes.iter().any(|attribute| {
        return attribute
            .name
            .as_bytes()
            .eq_ignore_ascii_case(SCOPE_ATTRIBUTE);
    }) {
        return Some(original);
    }
    let rest = original.strip_prefix(SCOPE_PREFIX)?;
    let mut characters = rest.chars();
    let first = characters.next()?;
    return Some(first.to_lowercase().chain(characters).collect());
}

fn scope_method(
    binding: &Binding,
    metadata: &CodebaseMetadata,
    source: &FunctionLikeMetadata,
) -> Option<(Word, FunctionLikeMetadata)> {
    let public = scope_name(source)?;
    let name = key(public.as_bytes());
    let mut function = FunctionLikeMetadata::new(
        FunctionLikeKind::Method,
        name,
        word(public.as_bytes()),
        source.span,
        MetadataFlags::empty(),
    );
    function.parameters = source.parameters.iter().skip(1).cloned().collect();
    let returns = declared_return(source)
        .filter(|union| return !union.is_void() && !union.is_mixed())
        .map_or_else(
            || return object_union(binding.receiver().clone()),
            |union| return binding.bind(metadata, union),
        );
    function.return_type_metadata = Some(TypeMetadata::new(returns, source.span));
    return Some((name, static_magic(function)));
}
