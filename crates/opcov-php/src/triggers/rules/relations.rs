use super::attributes::accessor_named;
use super::models::ModelUse;
use super::{Feature, Framework, Member};
use crate::eloquent::{
    Lookup, MODEL, Relationship, class_attribute, listed_strings, property_default, relationship,
};
use crate::hierarchy::Access;
use crate::laravel::model_event;
use crate::target::Resolution;
use crate::triggers::{Cause, Occasion, Side, Trigger};

const TOUCHES: &str = "$touches";
const TOUCHES_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Touches";
const TOUCHING_EVENTS: [&str; 3] = ["saved", "deleted", "restored"];
const LIFECYCLE_PREFIXES: [&str; 3] = ["boot", "initialize", "scope"];

pub(super) static FEATURE: Feature = Feature {
    rules: &[relations],
    creators: &[],
    callers: &[],
};

pub(super) fn touched(framework: Framework<'_>, model: &str) -> Vec<String> {
    let codebase = framework.codebase();
    let declared = property_default(codebase, model, TOUCHES).map_or_else(Vec::new, listed_strings);
    if !declared.is_empty() {
        return declared;
    }
    return class_attribute(codebase, model, TOUCHES_ATTRIBUTE, Lookup::Classes).map_or_else(
        Vec::new,
        |attribute| {
            return attribute
                .arguments
                .iter()
                .filter_map(|argument| return argument.value_type.as_ref())
                .flat_map(listed_strings)
                .collect();
        },
    );
}

pub(super) fn touching(model: &str) -> Vec<Occasion> {
    let events: Vec<String> = TOUCHING_EVENTS
        .iter()
        .map(|event| return (*event).to_owned())
        .collect();
    let Some(event) = model_event(model.to_owned(), &events, Resolution::Typed) else {
        return Vec::new();
    };
    return [(Side::Instance, event.instance), (Side::Query, event.query)]
        .into_iter()
        .filter(|(_, members)| return !members.is_empty())
        .map(|(side, members)| {
            return Occasion::Call {
                side,
                class: model.to_owned(),
                members,
            };
        })
        .collect();
}

fn relations(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    if member.access != Access::Shared
        || !hierarchy.is(member.class, MODEL) && !hierarchy.is_trait(member.class)
    {
        return Vec::new();
    }
    let codebase = framework.codebase();
    let Some(function) = codebase.get_method(member.class.as_bytes(), member.method.as_bytes())
    else {
        return Vec::new();
    };
    let name = function.original_name.to_string();
    let lifecycle = LIFECYCLE_PREFIXES
        .iter()
        .any(|prefix| return name.len() > prefix.len() && name.starts_with(prefix));
    let is_static = function
        .method_metadata
        .as_ref()
        .is_some_and(|method| return method.is_static);
    if lifecycle || is_static || accessor_named(function) || name.starts_with("__") {
        return Vec::new();
    }
    let sure = match relationship(codebase, function) {
        Relationship::Typed(_) => Resolution::Typed,
        Relationship::Possible => Resolution::ByName,
        Relationship::Not => return Vec::new(),
    };
    let mut occasions = vec![Occasion::Model(ModelUse::Relation {
        owner: member.class.to_owned(),
        name: name.clone(),
        sure,
    })];
    if touched(framework, member.class)
        .iter()
        .any(|relation| return relation == &name)
    {
        occasions.extend(touching(member.class));
    }
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions,
        resolution: Resolution::Typed,
    }];
}
