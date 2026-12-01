use mago_codex::metadata::CodebaseMetadata;

use super::models::{Instantiation, ModelUse, Reach, declares, fetching_relations};
use super::{Feature, Framework, Member, same};
use crate::eloquent::{MAKING, MODEL, listed_strings, model_factories};
use crate::hierarchy::Access;
use crate::laravel::models as models_of;
use crate::target::Resolution;
use crate::triggers::{Cause, Occasion, Side, Trigger};

const BOOT_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Boot";
const INITIALIZE_ATTRIBUTE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\Initialize";
const SCOPED_BY: &str = "Illuminate\\Database\\Eloquent\\Attributes\\ScopedBy";
const SCOPE: &str = "Illuminate\\Database\\Eloquent\\Scope";
const SCOPE_METHODS: [&str; 2] = ["apply", "extend"];
const BOOTING: [&str; 3] = ["boot", "booting", "booted"];
const BOOT_PREFIX: &str = "boot";
const INITIALIZE_PREFIX: &str = "initialize";

pub(super) static FEATURE: Feature = Feature {
    rules: &[boots, global_scopes],
    creators: &[],
    callers: &[],
};

fn suffix<'n>(name: &'n str, prefix: &str) -> Option<&'n str> {
    return name
        .strip_prefix(prefix)
        .filter(|rest| return !rest.is_empty());
}

fn instantiation(framework: Framework<'_>, member: &Member<'_>) -> Option<(String, Instantiation)> {
    let hierarchy = framework.hierarchy;
    if !hierarchy.is(member.class, MODEL) && !hierarchy.is_trait(member.class) {
        return None;
    }
    let function = framework
        .codebase()
        .get_method(member.class.as_bytes(), member.method.as_bytes())?;
    let name = function.original_name.to_string();
    let is_static = function
        .method_metadata
        .as_ref()
        .is_some_and(|method| return method.is_static);
    let attributed = |attribute: &str| {
        return function.attributes.iter().any(|found| {
            return found
                .name
                .as_bytes()
                .eq_ignore_ascii_case(attribute.as_bytes());
        });
    };
    if is_static && BOOTING.contains(&name.as_str()) && hierarchy.is(member.class, MODEL) {
        return Some((name, Instantiation::Always));
    }
    if is_static && attributed(BOOT_ATTRIBUTE) || attributed(INITIALIZE_ATTRIBUTE) {
        return Some((name, Instantiation::Always));
    }
    if is_static && let Some(basename) = suffix(&name, BOOT_PREFIX) {
        let basename = basename.to_owned();
        return Some((name, Instantiation::WithTrait(basename)));
    }
    if let Some(basename) = suffix(&name, INITIALIZE_PREFIX) {
        let basename = basename.to_owned();
        return Some((name, Instantiation::WithTrait(basename)));
    }
    return None;
}

fn factory_makes(
    codebase: &CodebaseMetadata,
    framework: Framework<'_>,
    owner: &str,
) -> Vec<Occasion> {
    let mut factories: Vec<String> = models_of(codebase)
        .iter()
        .filter(|model| return declares(framework.hierarchy, model, owner, None))
        .flat_map(|model| return model_factories(codebase, model))
        .collect();
    factories.sort();
    factories.dedup();
    return factories
        .into_iter()
        .map(|factory| {
            return Occasion::Call {
                side: Side::Instance,
                class: factory,
                members: MAKING
                    .iter()
                    .map(|member| return (*member).to_owned())
                    .collect(),
            };
        })
        .collect();
}

fn boots(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let Some((method, instantiation)) = instantiation(framework, member) else {
        return Vec::new();
    };
    let codebase = framework.codebase();
    let hierarchy = framework.hierarchy;
    let relations = fetching_relations(codebase, |model| {
        return declares(hierarchy, model, member.class, None);
    });
    let mut occasions = vec![Occasion::Model(ModelUse::Instantiated {
        owner: member.class.to_owned(),
        method,
        instantiation,
        relations,
    })];
    occasions.extend(factory_makes(codebase, framework, member.class));
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions,
        resolution: Resolution::Typed,
    }];
}

fn scoped_by(codebase: &CodebaseMetadata, model: &str) -> Vec<String> {
    let mut found = Vec::new();
    let mut current = codebase.get_class_like(model.as_bytes());
    while let Some(class) = current {
        if class
            .original_name
            .as_bytes()
            .eq_ignore_ascii_case(MODEL.as_bytes())
        {
            break;
        }
        let traits: Vec<_> = class
            .direct_trait_names()
            .filter_map(|used| return codebase.get_class_like(used.as_bytes()))
            .collect();
        let attributes = class
            .attributes
            .iter()
            .chain(traits.iter().flat_map(|used| return used.attributes.iter()))
            .filter(|attribute| {
                return attribute
                    .name
                    .as_bytes()
                    .eq_ignore_ascii_case(SCOPED_BY.as_bytes());
            });
        for attribute in attributes {
            found.extend(
                attribute
                    .arguments
                    .iter()
                    .filter_map(|argument| return argument.value_type.as_ref())
                    .flat_map(listed_strings),
            );
        }
        current = class
            .direct_parent_class
            .and_then(|parent| return codebase.get_class_like(parent.as_bytes()));
    }
    return found;
}

fn queried(framework: Framework<'_>, model: &str) -> Occasion {
    let hierarchy = framework.hierarchy;
    return Occasion::Model(ModelUse::Queried {
        model: model.to_owned(),
        reach: Reach::Executes,
        relations: fetching_relations(framework.codebase(), |related| {
            return hierarchy.exists(related) && hierarchy.is(related, model);
        }),
    });
}

fn global_scopes(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let codebase = framework.codebase();
    let hierarchy = framework.hierarchy;
    if member.access != Access::Shared
        || !SCOPE_METHODS
            .iter()
            .any(|method| return same(method, member.method))
        || !codebase.class_implements(member.class.as_bytes(), SCOPE.as_bytes())
    {
        return Vec::new();
    }
    let mut typed: Vec<String> = models_of(codebase)
        .into_iter()
        .filter(|model| {
            return scoped_by(codebase, model)
                .iter()
                .any(|scope| return hierarchy.exists(scope) && hierarchy.is(scope, member.class));
        })
        .collect();
    let mut by_name: Vec<String> = Vec::new();
    for (model, sure) in framework
        .hooks
        .models()
        .scoped_models(hierarchy, member.class)
    {
        if sure {
            typed.push(model);
        } else {
            by_name.push(model);
        }
    }
    let mut triggers = Vec::new();
    for (models, resolution) in [(typed, Resolution::Typed), (by_name, Resolution::ByName)] {
        let mut models = models;
        models.sort();
        models.dedup();
        if models.is_empty() {
            continue;
        }
        triggers.push(Trigger {
            cause: Cause::Implicit,
            occasions: models
                .iter()
                .map(|model| return queried(framework, model))
                .collect(),
            resolution,
        });
    }
    return triggers;
}
