use mago_codex::metadata::function_like::FunctionLikeMetadata;

pub(crate) const MODEL: &str = "Illuminate\\Database\\Eloquent\\Model";
pub(crate) const BUILDER: &str = "Illuminate\\Database\\Eloquent\\Builder";
pub(crate) const COLLECTION: &str = "Illuminate\\Database\\Eloquent\\Collection";
pub(crate) const QUERY_BUILDER: &str = "Illuminate\\Database\\Query\\Builder";
pub(crate) const RELATION: &str = "Illuminate\\Database\\Eloquent\\Relations\\Relation";
pub(crate) const NEW_QUERY: &str = "newQuery";
pub(crate) const MODEL_TEMPLATE: &str = "TModel";
pub(crate) const RELATED_TEMPLATE: &str = "TRelatedModel";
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
