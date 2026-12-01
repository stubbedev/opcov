use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::union::TUnion;

use super::inflector::plural_studly;
use crate::eloquent::{self, Lookup, attribute_argument, class_attribute, property_default, snake};

const TABLE_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Table";
const TABLE_PROPERTY: &str = "$table";
const KEY_PROPERTY: &str = "$primaryKey";
const CONNECTION_PROPERTY: &str = "$connection";
const CONNECTION_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Connection";
const GET_TABLE: &[u8] = b"getTable";
const GET_KEY_NAME: &[u8] = b"getKeyName";
const GET_CONNECTION_NAME: &[u8] = b"getConnectionName";
const GET_FOREIGN_KEY: &[u8] = b"getForeignKey";
const NAME_ARGUMENT: &[u8] = b"name";
const KEY_ARGUMENT: &[u8] = b"key";
const DEFAULT_KEY: &str = "id";
const NAMESPACE_SEPARATOR: char = '\\';

enum Literal {
    Null,
    Text(String),
    Other,
}

fn literal(union: Option<&TUnion>) -> Literal {
    let Some(union) = union else {
        return Literal::Null;
    };
    if union.is_null() {
        return Literal::Null;
    }
    return union
        .get_single_literal_string_value()
        .map_or(Literal::Other, |text| {
            return Literal::Text(String::from_utf8_lossy(text).into_owned());
        });
}

fn framework_declares(metadata: &CodebaseMetadata, model: &str, method: &[u8]) -> bool {
    return metadata
        .get_declaring_method_class(model.as_bytes(), method)
        .is_some_and(|declaring| {
            return declaring
                .as_bytes()
                .eq_ignore_ascii_case(eloquent::MODEL.as_bytes());
        });
}

fn attribute_value(
    metadata: &CodebaseMetadata,
    model: &str,
    position: usize,
    name: &[u8],
) -> Option<Literal> {
    let attribute = class_attribute(metadata, model, TABLE_ATTRIBUTE, Lookup::Classes)?;
    return Some(attribute_argument(attribute, position, Some(name)).map_or(
        Literal::Null,
        |argument| {
            return literal(argument.value_type.as_ref());
        },
    ));
}

fn own_table_attribute(metadata: &CodebaseMetadata, model: &str) -> bool {
    return metadata
        .get_class_like(model.as_bytes())
        .is_some_and(|class| {
            return class.attributes.iter().any(|attribute| {
                return attribute
                    .name
                    .as_bytes()
                    .eq_ignore_ascii_case(TABLE_ATTRIBUTE.as_bytes());
            });
        });
}

pub(crate) fn table_of(metadata: &CodebaseMetadata, model: &str) -> Option<String> {
    let class = metadata.get_class_like(model.as_bytes())?;
    if !framework_declares(metadata, model, GET_TABLE) {
        return None;
    }
    let declares = metadata
        .get_declaring_property_class(model.as_bytes(), TABLE_PROPERTY.as_bytes())
        .is_some_and(|declaring| return declaring == class.name);
    let attributed = attribute_value(metadata, model, 0, NAME_ARGUMENT).unwrap_or(Literal::Null);
    let chosen = if !declares && own_table_attribute(metadata, model) {
        attributed
    } else {
        match literal(property_default(metadata, model, TABLE_PROPERTY)) {
            Literal::Null => attributed,
            set => set,
        }
    };
    return match chosen {
        Literal::Text(table) => Some(table),
        Literal::Other => None,
        Literal::Null => {
            let original = class.original_name.to_string();
            let basename = original
                .rsplit(NAMESPACE_SEPARATOR)
                .next()
                .unwrap_or(&original);
            plural_studly(basename).map(|plural| return snake(&plural))
        }
    };
}

pub(crate) fn key_of(metadata: &CodebaseMetadata, model: &str) -> Option<String> {
    if !framework_declares(metadata, model, GET_KEY_NAME) {
        return None;
    }
    let Literal::Text(key) = literal(property_default(metadata, model, KEY_PROPERTY)) else {
        return None;
    };
    if key != DEFAULT_KEY {
        return Some(key);
    }
    return match attribute_value(metadata, model, 1, KEY_ARGUMENT) {
        None | Some(Literal::Null) => Some(key),
        Some(Literal::Text(attributed)) => Some(attributed),
        Some(Literal::Other) => None,
    };
}

pub(crate) fn default_connection(metadata: &CodebaseMetadata, model: &str) -> bool {
    return framework_declares(metadata, model, GET_CONNECTION_NAME)
        && matches!(
            literal(property_default(metadata, model, CONNECTION_PROPERTY)),
            Literal::Null
        )
        && class_attribute(metadata, model, CONNECTION_ATTRIBUTE, Lookup::Classes).is_none();
}

pub(crate) fn foreign_key_of(metadata: &CodebaseMetadata, model: &str) -> Option<String> {
    if !framework_declares(metadata, model, GET_FOREIGN_KEY) {
        return None;
    }
    let class = metadata.get_class_like(model.as_bytes())?;
    let original = class.original_name.to_string();
    let basename = original
        .rsplit(NAMESPACE_SEPARATOR)
        .next()
        .unwrap_or(&original);
    return Some(format!("{}_{}", snake(basename), key_of(metadata, model)?));
}
