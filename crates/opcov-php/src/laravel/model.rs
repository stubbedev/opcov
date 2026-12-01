mod attributes;
mod casts;
mod evaluated;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::flags::MetadataFlags;
use mago_codex::metadata::function_like::{FunctionLikeKind, FunctionLikeMetadata};
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::get_int;
use mago_codex::ttype::union::TUnion;
use mago_word::{Word, word};

pub(crate) use attributes::{Attribute, attribute};
pub(super) use evaluated::{
    evaluate as evaluate_bodies, evaluates_body, install as install_bodies,
};

use super::members::{
    Binding, Forwarding, Member, Members, declared_return, key, named_objects, object,
    object_union, static_magic,
};
use crate::eloquent::{self, Lookup, attribute_argument, class_attribute};
use crate::facts::{Magic, serves};
use crate::hierarchy::{Hierarchy, Scope};
use crate::types::literal_strings;

pub(super) const MODEL: &[u8] = eloquent::MODEL.as_bytes();
pub(super) const ELOQUENT_BUILDER: &[u8] = eloquent::BUILDER.as_bytes();
pub(super) const COLLECTION: &[u8] = eloquent::COLLECTION.as_bytes();
pub(super) const MODEL_TEMPLATE: &[u8] = eloquent::MODEL_TEMPLATE.as_bytes();
pub(super) const QUERY_BUILDER: &[u8] = eloquent::QUERY_BUILDER.as_bytes();
pub(super) const RELATION: &[u8] = eloquent::RELATION.as_bytes();
const KEY_TEMPLATE: &[u8] = b"TKey";
const QUERY_FACTORIES: [&[u8]; 5] = [
    b"query",
    eloquent::NEW_QUERY.as_bytes(),
    b"newModelQuery",
    b"newQueryWithoutScopes",
    b"newQueryWithoutRelationships",
];
const HAS_FACTORY: &[u8] = b"Illuminate\\Database\\Eloquent\\Factories\\HasFactory";
const FACTORY_METHOD: &[u8] = b"factory";
const NEW_FACTORY: &[u8] = b"newFactory";
const FACTORY_PROPERTY: &[u8] = b"$factory";
const USE_FACTORY: &str = "Illuminate\\Database\\Eloquent\\Attributes\\UseFactory";
const FACTORY_NAMESPACE: &str = "Database\\Factories\\";
const FACTORY_SUFFIX: &str = "Factory";
const MODELS_SEGMENT: &str = "Models";
const TO_MANY: [&[u8]; 5] = [
    b"Illuminate\\Database\\Eloquent\\Relations\\HasMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\BelongsToMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\MorphMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\MorphToMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\HasManyThrough",
];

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
                && !serves(
                    Hierarchy(metadata),
                    Magic::Call,
                    &self.builder.name.to_string(),
                    &scope.original_name.to_string(),
                    Scope::Class(eloquent::MODEL),
                )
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
        if let Some(factory) = factory_method(metadata, self.name) {
            members.insert(key(FACTORY_METHOD), factory);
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

fn attributed(metadata: &CodebaseMetadata, model: Word, choice: &Choice) -> Option<Found> {
    let attribute = class_attribute(
        metadata,
        &model.to_string(),
        &String::from_utf8_lossy(choice.attribute),
        choice.lookup,
    )?;
    let Some(value) = attribute_argument(attribute, 0, choice.parameter) else {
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
    let (relation, related) = eloquent::relation_of(metadata, function)?;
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

fn scope_method(
    binding: &Binding,
    metadata: &CodebaseMetadata,
    source: &FunctionLikeMetadata,
) -> Option<(Word, FunctionLikeMetadata)> {
    let public = eloquent::scope(source)?.name;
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

fn factory_classes(metadata: &CodebaseMetadata, union: &TUnion) -> Vec<Word> {
    return named_objects(union)
        .filter(|returned| {
            return !returned
                .name
                .as_bytes()
                .eq_ignore_ascii_case(eloquent::FACTORY.as_bytes())
                && metadata.is_instance_of(returned.name.as_bytes(), eloquent::FACTORY.as_bytes());
        })
        .filter_map(|returned| return original(metadata, returned.name.as_bytes()))
        .collect();
}

fn conventional_factories(metadata: &CodebaseMetadata, model: Word) -> Vec<Word> {
    let name = model.to_string();
    let segments: Vec<&str> = name.split('\\').collect();
    let mut found = Vec::new();
    for start in 1..segments.len() {
        let rest = segments.get(start..).unwrap_or_default();
        let stripped = match rest.split_first() {
            Some((first, tail)) if *first == MODELS_SEGMENT && !tail.is_empty() => tail,
            _ => rest,
        };
        let candidate = format!("{FACTORY_NAMESPACE}{}{FACTORY_SUFFIX}", stripped.join("\\"));
        if metadata.is_instance_of(candidate.as_bytes(), eloquent::FACTORY.as_bytes())
            && let Some(class) = original(metadata, candidate.as_bytes())
            && !found.contains(&class)
        {
            found.push(class);
        }
    }
    return found;
}

fn chosen_factories(metadata: &CodebaseMetadata, model: Word) -> Vec<Word> {
    let overridden = metadata
        .get_declaring_method_class(model.as_bytes(), NEW_FACTORY)
        .filter(|declaring| return !declaring.as_bytes().eq_ignore_ascii_case(HAS_FACTORY));
    if overridden.is_some() {
        let returned = bound_return(metadata, model, NEW_FACTORY);
        let mut found = returned
            .as_ref()
            .map_or_else(Vec::new, |union| return factory_classes(metadata, union));
        if returned
            .as_ref()
            .is_none_or(|union| return union.is_nullable() || found.is_empty())
        {
            found.extend(conventional_factories(metadata, model));
        }
        return found;
    }
    let assigned = metadata
        .get_declaring_property_class(model.as_bytes(), FACTORY_PROPERTY)
        .filter(|declaring| return !declaring.as_bytes().eq_ignore_ascii_case(HAS_FACTORY))
        .and_then(|_| return metadata.get_declaring_property(model.as_bytes(), FACTORY_PROPERTY))
        .and_then(|property| return property.default_type_metadata.as_ref())
        .and_then(|default| return literal_class(metadata, &default.type_union));
    if let Some(factory) = assigned {
        return vec![factory];
    }
    let attributed = metadata
        .get_class_like(model.as_bytes())
        .and_then(|class| {
            return class.attributes.iter().find(|attribute| {
                return attribute
                    .name
                    .as_bytes()
                    .eq_ignore_ascii_case(USE_FACTORY.as_bytes());
            });
        })
        .and_then(|attribute| return attribute_argument(attribute, 0, Some(b"factoryClass")))
        .and_then(|argument| return argument.value_type.as_ref())
        .and_then(|value| return literal_class(metadata, value));
    if let Some(factory) = attributed {
        return vec![factory];
    }
    return conventional_factories(metadata, model);
}

fn factory_method(metadata: &CodebaseMetadata, model: Word) -> Option<Member> {
    if !metadata.class_uses_trait(model.as_bytes(), HAS_FACTORY)
        && !metadata
            .get_class_like(model.as_bytes())
            .is_some_and(|class| {
                return class.all_parent_classes.iter().any(|parent| {
                    return metadata.class_uses_trait(parent.as_bytes(), HAS_FACTORY);
                });
            })
    {
        return None;
    }
    if bound_return(metadata, model, FACTORY_METHOD)
        .is_some_and(|returned| return !factory_classes(metadata, &returned).is_empty())
    {
        return None;
    }
    let factories = chosen_factories(metadata, model);
    if factories.is_empty() {
        return None;
    }
    let source = metadata.get_declaring_method(model.as_bytes(), FACTORY_METHOD)?;
    let mut function = source.clone();
    let returned = TUnion::from_vec(
        factories
            .into_iter()
            .map(|factory| {
                return TAtomic::Object(mago_codex::ttype::atomic::object::TObject::Named(object(
                    factory, None,
                )));
            })
            .collect(),
    );
    function.return_type_metadata = Some(TypeMetadata::new(returned, source.span));
    function.return_type_declaration_metadata = None;
    return Some(Member::Method {
        name: key(FACTORY_METHOD),
        function: Box::new(function),
    });
}
