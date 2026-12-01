use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;

use super::models::{AttributeName, ModelUse};
use super::{Feature, Framework, Member, same};
use crate::eloquent::{ATTRIBUTE, MODEL, Use, appends_of, caster_classes, casts_of, folded};
use crate::hierarchy::Access;
use crate::laravel::models as models_of;
use crate::target::Resolution;
use crate::triggers::{Cause, Occasion, Trigger};

const GET_PREFIX: &str = "get";
const SET_PREFIX: &str = "set";
const MUTATOR_SUFFIX: &str = "Attribute";
const CASTS_ATTRIBUTES: &str = "Illuminate\\Contracts\\Database\\Eloquent\\CastsAttributes";
const CASTS_INBOUND: &str = "Illuminate\\Contracts\\Database\\Eloquent\\CastsInboundAttributes";
const SERIALIZES: &str = "Illuminate\\Contracts\\Database\\Eloquent\\SerializesCastableAttributes";
const CASTABLE: &str = "Illuminate\\Contracts\\Database\\Eloquent\\Castable";
const CASTER_GET: &str = "get";
const CASTER_SET: &str = "set";
const CASTER_SERIALIZE: &str = "serialize";
const CAST_USING: &str = "castUsing";
const SERIALIZED_OVERRIDES: [(&str, Resolution); 5] = [
    ("toArray", Resolution::Typed),
    ("jsonSerialize", Resolution::Typed),
    ("attributesToArray", Resolution::Typed),
    ("relationsToArray", Resolution::Typed),
    ("serializeDate", Resolution::ByName),
];

pub(super) static FEATURE: Feature = Feature {
    rules: &[accessors, casters, serialization],
    creators: &[],
    callers: &[],
};

fn implicit(occasions: Vec<Occasion>) -> Vec<Trigger> {
    if occasions.is_empty() {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions,
        resolution: Resolution::Typed,
    }];
}

fn eloquent_member(framework: Framework<'_>, member: &Member<'_>) -> bool {
    let hierarchy = framework.hierarchy;
    return member.access == Access::Shared
        && (hierarchy.is(member.class, MODEL) || hierarchy.is_trait(member.class));
}

fn declared<'c>(framework: Framework<'c>, member: &Member<'_>) -> Option<&'c FunctionLikeMetadata> {
    return framework
        .codebase()
        .get_method(member.class.as_bytes(), member.method.as_bytes());
}

fn studly_between<'n>(name: &'n str, prefix: &str) -> Option<&'n str> {
    let head = name.get(..prefix.len())?;
    if !same(head, prefix) {
        return None;
    }
    let rest = name.get(prefix.len()..)?;
    let tail = rest.len().checked_sub(MUTATOR_SUFFIX.len())?;
    let (studly, suffix) = (rest.get(..tail)?, rest.get(tail..)?);
    return (!studly.is_empty() && same(suffix, MUTATOR_SUFFIX)).then_some(studly);
}

pub(super) fn returns_attribute(function: &FunctionLikeMetadata) -> bool {
    return function
        .return_type_declaration_metadata
        .as_ref()
        .is_some_and(|declared| {
            return declared.type_union.types.iter().any(|atomic| {
                return matches!(
                    atomic,
                    TAtomic::Object(TObject::Named(named))
                        if named.name.as_bytes().eq_ignore_ascii_case(ATTRIBUTE.as_bytes())
                );
            });
        });
}

pub(super) fn accessor_named(function: &FunctionLikeMetadata) -> bool {
    let name = function.original_name.to_string();
    return returns_attribute(function)
        || studly_between(&name, GET_PREFIX).is_some()
        || studly_between(&name, SET_PREFIX).is_some();
}

fn serialized_as(framework: Framework<'_>, owner: &str, studly: &str) -> Resolution {
    let appended = appends_of(framework.codebase(), owner)
        .iter()
        .any(|appended| return folded(appended) == folded(studly));
    return if appended {
        Resolution::Typed
    } else {
        Resolution::ByName
    };
}

fn accessors(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if !eloquent_member(framework, member) {
        return Vec::new();
    }
    let Some(function) = declared(framework, member) else {
        return Vec::new();
    };
    let name = function.original_name.to_string();
    let attribute = |studly: &str, uses: Use, serialized: bool| {
        return Occasion::Model(ModelUse::Attribute {
            owner: member.class.to_owned(),
            method: Some(name.clone()),
            name: AttributeName::Studly(studly.to_owned()),
            uses,
            serialized: serialized.then(|| return serialized_as(framework, member.class, studly)),
        });
    };
    let mut occasions = Vec::new();
    if let Some(studly) = studly_between(&name, GET_PREFIX) {
        occasions.push(attribute(studly, Use::Get, true));
    }
    if let Some(studly) = studly_between(&name, SET_PREFIX) {
        occasions.push(attribute(studly, Use::Set, false));
    }
    if returns_attribute(function) {
        occasions.push(attribute(&name, Use::GetSet, true));
    }
    return implicit(occasions);
}

fn caster_uses(
    framework: Framework<'_>,
    class: &str,
    method: &str,
) -> Option<(Use, Option<Resolution>)> {
    let codebase = framework.codebase();
    let implements =
        |interface: &str| return codebase.class_implements(class.as_bytes(), interface.as_bytes());
    if same(method, CASTER_GET) && implements(CASTS_ATTRIBUTES) {
        return Some((Use::Get, Some(Resolution::ByName)));
    }
    if same(method, CASTER_SET) && (implements(CASTS_ATTRIBUTES) || implements(CASTS_INBOUND)) {
        return Some((Use::Set, None));
    }
    if same(method, CAST_USING) && implements(CASTABLE) {
        return Some((Use::GetSet, Some(Resolution::ByName)));
    }
    return None;
}

fn casters(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared {
        return Vec::new();
    }
    let codebase = framework.codebase();
    let serializing = same(member.method, CASTER_SERIALIZE)
        && codebase.class_implements(member.class.as_bytes(), SERIALIZES.as_bytes());
    let uses = caster_uses(framework, member.class, member.method);
    if uses.is_none() && !serializing {
        return Vec::new();
    }
    let hierarchy = framework.hierarchy;
    let mut occasions = Vec::new();
    for model in models_of(codebase) {
        for (key, cast) in casts_of(codebase, &model) {
            let cast_by = caster_classes(codebase, &cast)
                .iter()
                .any(|caster| return hierarchy.is(caster, member.class));
            if !cast_by {
                continue;
            }
            if let Some((uses, serialized)) = uses {
                occasions.push(Occasion::Model(ModelUse::Attribute {
                    owner: model.clone(),
                    method: None,
                    name: AttributeName::Exact(key),
                    uses,
                    serialized,
                }));
            }
            if serializing {
                occasions.push(Occasion::Model(ModelUse::Serialized {
                    owner: model.clone(),
                    method: None,
                    sure: Resolution::ByName,
                }));
            }
        }
    }
    return implicit(occasions);
}

fn serialization(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared || !framework.hierarchy.is(member.class, MODEL) {
        return Vec::new();
    }
    let occasions = SERIALIZED_OVERRIDES
        .iter()
        .filter(|(method, _)| return same(method, member.method))
        .map(|(method, sure)| {
            return Occasion::Model(ModelUse::Serialized {
                owner: member.class.to_owned(),
                method: Some((*method).to_owned()),
                sure: *sure,
            });
        })
        .collect();
    return implicit(occasions);
}
