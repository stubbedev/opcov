use mago_codex::metadata::CodebaseMetadata;
use mago_codex::symbol::SymbolKind;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::atomic::scalar::class_like_string::TClassLikeString;
use mago_codex::ttype::template::TemplateResult;
use mago_codex::ttype::template::inferred_type_replacer;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{get_bool, get_float, get_int, get_string};
use mago_word::word;

use super::super::members::{Binding, declared_return, key, named_objects, object, object_union};
use crate::types::union_of;

const CASTABLE: &[u8] = b"Illuminate\\Contracts\\Database\\Eloquent\\Castable";
const CASTS_ATTRIBUTES: &[u8] = b"Illuminate\\Contracts\\Database\\Eloquent\\CastsAttributes";
const CASTS_INBOUND: &[u8] = b"Illuminate\\Contracts\\Database\\Eloquent\\CastsInboundAttributes";
const SUPPORT_COLLECTION: &[u8] = b"Illuminate\\Support\\Collection";
const CAST_USING: &[u8] = b"castUsing";
const CASTER_GET: &[u8] = b"get";
const AS_DATE: &[u8] = b"asDate";
pub(super) const AS_DATE_TIME: &[u8] = b"asDateTime";
const AS_TIMESTAMP: &[u8] = b"asTimestamp";
const TO_IMMUTABLE: &[u8] = b"toImmutable";
const ENCRYPTED_PREFIX: &str = "encrypted:";
const ARGUMENTS: char = ':';
const ARGUMENT_SEPARATOR: char = ',';
const CUSTOM_DATE_TIME: [&str; 2] = ["date:", "datetime:"];
const IMMUTABLE_CUSTOM_DATE_TIME: [&str; 2] = ["immutable_date:", "immutable_datetime:"];
const DECIMAL_PREFIX: &str = "decimal:";
const ENCRYPTED: [&str; 5] = [
    "encrypted",
    "encrypted:array",
    "encrypted:collection",
    "encrypted:json",
    "encrypted:object",
];
const PRIMITIVE_CAST_TYPES: [&str; 27] = [
    "array",
    "bool",
    "boolean",
    "collection",
    "custom_datetime",
    "date",
    "datetime",
    "decimal",
    "double",
    "encrypted",
    "encrypted:array",
    "encrypted:collection",
    "encrypted:json",
    "encrypted:object",
    "float",
    "hashed",
    "immutable_date",
    "immutable_datetime",
    "immutable_custom_datetime",
    "int",
    "integer",
    "json",
    "json:unicode",
    "object",
    "real",
    "string",
    "timestamp",
];

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Typing {
    Typed(TUnion),
    Untyped,
}

impl Typing {
    pub(super) fn or(self, other: Self) -> Self {
        let (Self::Typed(left), Self::Typed(right)) = (self, other) else {
            return Self::Untyped;
        };
        let mut types = left.types.to_vec();
        for atomic in right.types.iter() {
            if !types.contains(atomic) {
                types.push(atomic.clone());
            }
        }
        return union_of(types).map_or(Self::Untyped, Self::Typed);
    }

    fn nullable(self) -> Self {
        return self.or(Self::Typed(TUnion::from_atomic(TAtomic::Null)));
    }

    pub(super) fn of(union: TUnion) -> Self {
        if union.is_mixed() || union.types.is_empty() {
            return Self::Untyped;
        }
        return Self::Typed(union);
    }
}

enum Primitive {
    Int,
    Float,
    Text,
    Bool,
    Collection,
    Date,
    DateTime,
    ImmutableDate,
    ImmutableDateTime,
    Timestamp,
    Raw,
}

fn primitive(cast_type: &str) -> Option<Primitive> {
    return Some(match cast_type {
        "int" | "integer" => Primitive::Int,
        "real" | "float" | "double" => Primitive::Float,
        "decimal" | "string" => Primitive::Text,
        "bool" | "boolean" => Primitive::Bool,
        "object" | "array" | "json" | "json:unicode" => Primitive::Raw,
        "collection" => Primitive::Collection,
        "date" => Primitive::Date,
        "datetime" | "custom_datetime" => Primitive::DateTime,
        "immutable_date" => Primitive::ImmutableDate,
        "immutable_custom_datetime" | "immutable_datetime" => Primitive::ImmutableDateTime,
        "timestamp" => Primitive::Timestamp,
        _ => return None,
    });
}

fn class_kind(metadata: &CodebaseMetadata, class: &str) -> Option<SymbolKind> {
    return metadata
        .class_likes
        .get(&key(class.as_bytes()))
        .map(|found| return found.kind);
}

fn class_exists(metadata: &CodebaseMetadata, class: &str) -> bool {
    return matches!(
        class_kind(metadata, class),
        Some(SymbolKind::Class | SymbolKind::Enum)
    );
}

fn cast_type(metadata: &CodebaseMetadata, cast: &str) -> String {
    if CUSTOM_DATE_TIME
        .iter()
        .any(|prefix| return cast.starts_with(prefix))
    {
        return "custom_datetime".to_owned();
    }
    if IMMUTABLE_CUSTOM_DATE_TIME
        .iter()
        .any(|prefix| return cast.starts_with(prefix))
    {
        return "immutable_custom_datetime".to_owned();
    }
    if cast.starts_with(DECIMAL_PREFIX) {
        return "decimal".to_owned();
    }
    if class_exists(metadata, cast) {
        return cast.to_owned();
    }
    return cast.trim().to_ascii_lowercase();
}

pub(super) fn model_method(
    metadata: &CodebaseMetadata,
    receiver: &TNamedObject,
    method: &[u8],
) -> Typing {
    let Some(declared) = metadata
        .get_declaring_method(receiver.name.as_bytes(), method)
        .and_then(declared_return)
    else {
        return Typing::Untyped;
    };
    return Typing::of(Binding::for_object(metadata, receiver.clone()).bind(metadata, declared));
}

fn immutable(metadata: &CodebaseMetadata, mutable: Typing) -> Typing {
    let Typing::Typed(union) = mutable else {
        return Typing::Untyped;
    };
    if union
        .types
        .iter()
        .any(|atomic| return !matches!(atomic, TAtomic::Object(TObject::Named(_))))
    {
        return Typing::Untyped;
    }
    return named_objects(&union)
        .map(|date| return model_method(metadata, date, TO_IMMUTABLE))
        .reduce(Typing::or)
        .unwrap_or(Typing::Untyped);
}

impl Primitive {
    fn typing(&self, metadata: &CodebaseMetadata, model: &TNamedObject) -> Typing {
        return match self {
            Self::Int => Typing::Typed(get_int()),
            Self::Float => Typing::Typed(get_float()),
            Self::Text => Typing::Typed(get_string()),
            Self::Bool => Typing::Typed(get_bool()),
            Self::Collection => Typing::Typed(object_union(object(word(SUPPORT_COLLECTION), None))),
            Self::Date => model_method(metadata, model, AS_DATE),
            Self::DateTime => model_method(metadata, model, AS_DATE_TIME),
            Self::ImmutableDate => immutable(metadata, model_method(metadata, model, AS_DATE)),
            Self::ImmutableDateTime => {
                immutable(metadata, model_method(metadata, model, AS_DATE_TIME))
            }
            Self::Timestamp => model_method(metadata, model, AS_TIMESTAMP),
            Self::Raw => Typing::Untyped,
        };
    }
}

pub(super) fn typed(metadata: &CodebaseMetadata, model: &TNamedObject, cast: &str) -> Typing {
    let cast_type = cast_type(metadata, cast);
    let decrypted = if ENCRYPTED.contains(&cast_type.as_str()) {
        cast_type
            .strip_prefix(ENCRYPTED_PREFIX)
            .unwrap_or(&cast_type)
            .to_owned()
    } else {
        cast_type
    };
    if let Some(primitive) = primitive(&decrypted) {
        return primitive.typing(metadata, model).nullable();
    }
    if !PRIMITIVE_CAST_TYPES.contains(&cast)
        && !metadata.is_instance_of(cast.as_bytes(), CASTABLE)
        && class_kind(metadata, cast) == Some(SymbolKind::Enum)
    {
        let Some(enumeration) = metadata.class_likes.get(&key(cast.as_bytes())) else {
            return Typing::Untyped;
        };
        return Typing::Typed(object_union(object(enumeration.original_name, None))).nullable();
    }
    let (class, arguments) =
        cast.split_once(ARGUMENTS)
            .map_or((cast, Vec::new()), |(class, arguments)| {
                return (class, arguments.split(ARGUMENT_SEPARATOR).collect());
            });
    if PRIMITIVE_CAST_TYPES.contains(&class) || !class_exists(metadata, class) {
        return Typing::Untyped;
    }
    return casters(metadata, class, &arguments).map_or(Typing::Untyped, |casters| {
        return casters
            .iter()
            .map(|caster| return got(metadata, caster))
            .reduce(Typing::or)
            .unwrap_or(Typing::Untyped);
    });
}

fn casters(
    metadata: &CodebaseMetadata,
    class: &str,
    arguments: &[&str],
) -> Option<Vec<TNamedObject>> {
    let found = metadata.class_likes.get(&key(class.as_bytes()))?;
    if !metadata.is_instance_of(class.as_bytes(), CASTABLE) {
        return Some(vec![object(found.original_name, None)]);
    }
    let function = metadata.get_declaring_method(class.as_bytes(), CAST_USING)?;
    let declared = declared_return(function)?;
    let mut templates = TemplateResult::default();
    if let Some(parameter) = function.parameters.first().and_then(|parameter| {
        return parameter
            .type_metadata
            .as_ref()
            .or(parameter.type_declaration_metadata.as_ref());
    }) {
        bind_classes(metadata, &parameter.type_union, arguments, &mut templates);
    }
    let inferred = inferred_type_replacer::replace(declared, &templates, metadata);
    let returned =
        Binding::for_object(metadata, object(found.original_name, None)).bind(metadata, &inferred);
    return returned
        .types
        .iter()
        .map(|atomic| {
            return match atomic {
                TAtomic::Object(TObject::Named(named)) => Some(named.clone()),
                TAtomic::Scalar(TScalar::ClassLikeString(TClassLikeString::Literal { value })) => {
                    Some(object(*value, None))
                }
                TAtomic::Scalar(TScalar::ClassLikeString(
                    TClassLikeString::OfType { constraint, .. }
                    | TClassLikeString::Generic { constraint, .. },
                )) => match constraint.as_ref() {
                    TAtomic::Object(TObject::Named(named)) => Some(named.clone()),
                    _ => None,
                },
                _ => None,
            };
        })
        .collect();
}

fn bind_classes(
    metadata: &CodebaseMetadata,
    parameter: &TUnion,
    arguments: &[&str],
    templates: &mut TemplateResult,
) {
    for atomic in parameter.types.iter() {
        let elements: Vec<(usize, &TUnion)> = match atomic {
            TAtomic::Array(TArray::List(list)) => list
                .known_elements
                .iter()
                .flat_map(|known| return known.iter())
                .map(|(position, (_, element))| return (*position, element))
                .collect(),
            _ => Vec::new(),
        };
        for (position, element) in elements {
            let Some(class) = arguments
                .get(position)
                .and_then(|argument| return metadata.class_likes.get(&key(argument.as_bytes())))
            else {
                continue;
            };
            for inner in element.types.iter() {
                if let TAtomic::Scalar(TScalar::ClassLikeString(TClassLikeString::Generic {
                    parameter_name,
                    defining_entity,
                    ..
                })) = inner
                {
                    templates.add_lower_bound(
                        *parameter_name,
                        *defining_entity,
                        object_union(object(class.original_name, None)),
                    );
                }
            }
        }
    }
}

fn got(metadata: &CodebaseMetadata, caster: &TNamedObject) -> Typing {
    if metadata.is_instance_of(caster.name.as_bytes(), CASTS_INBOUND) {
        return Typing::Untyped;
    }
    let binding = Binding::for_object(metadata, caster.clone());
    let own = metadata
        .get_declaring_method(caster.name.as_bytes(), CASTER_GET)
        .and_then(declared_return)
        .filter(|declared| return !declared.is_mixed());
    let declared = own.or_else(|| {
        return metadata
            .is_instance_of(caster.name.as_bytes(), CASTS_ATTRIBUTES)
            .then(|| return metadata.get_declaring_method(CASTS_ATTRIBUTES, CASTER_GET))
            .flatten()
            .and_then(declared_return);
    });
    return declared.map_or(Typing::Untyped, |declared| {
        return Typing::of(binding.bind(metadata, declared));
    });
}
