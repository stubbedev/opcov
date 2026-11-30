use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::visibility::Visibility;

use super::{Feature, Framework, Member};
use crate::eloquent::{self, BUILDER, Declared, MODEL, NEW_QUERY, RELATION, lowered_first};
use crate::facts::{Magic, real_method, serves};
use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::{
    ModelEvent, base_model, matches_pattern, model_event, model_event_names, models as models_of,
};
use crate::sites::Calling;
use crate::target::Resolution;
use crate::triggers::{Cause, Event, Occasion, Side, Trigger};
use crate::types::Classes;

const ELOQUENT_PREFIX: &str = "eloquent.";
const ELOQUENT_SEPARATOR: &str = ": ";
const THROUGH: &str = "through";
const MODEL_CALLS: [&str; 8] = [
    "increment",
    "decrement",
    "incrementQuietly",
    "decrementQuietly",
    "incrementEach",
    "decrementEach",
    "incrementEachQuietly",
    "decrementEachQuietly",
];

pub(super) static FEATURE: Feature = Feature {
    rules: &[model_hooks, scopes],
    created: &[],
    creators: &[],
    callers: &[],
};

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Shadow {
    Possible,
    Certain,
}

impl Shadow {
    const fn of(holder: Option<&String>, sure: Resolution) -> Self {
        return match (holder, sure) {
            (Some(_), Resolution::Typed) => Self::Certain,
            (None, _) | (Some(_), Resolution::ByName) => Self::Possible,
        };
    }

    const fn past(shadow: Option<Self>) -> Option<Resolution> {
        return match shadow {
            None => Some(Resolution::Typed),
            Some(Self::Possible) => Some(Resolution::ByName),
            Some(Self::Certain) => None,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Shadows {
    builder: Option<Shadow>,
    relation: Option<Shadow>,
    resolvers: Vec<(Option<String>, Shadow)>,
}

impl Shadows {
    fn of(framework: Framework<'_>, name: &str) -> Self {
        let hierarchy = framework.hierarchy;
        let macros = framework.hooks.macros_naming(name, |mixin| {
            return real_method(hierarchy.codebase(), mixin, name)
                .is_some_and(|(_, visibility)| return visibility != Visibility::Private);
        });
        let on = |family: &str| {
            return macros
                .iter()
                .filter(|(holder, _)| {
                    return holder
                        .as_deref()
                        .is_none_or(|holder| return hierarchy.is(holder, family));
                })
                .map(|(holder, sure)| return Shadow::of(holder.as_ref(), *sure))
                .max();
        };
        return Self {
            builder: on(BUILDER),
            relation: on(RELATION),
            resolvers: framework
                .hooks
                .relations_naming(name)
                .into_iter()
                .map(|(model, sure)| {
                    let shadow = Shadow::of(model.as_ref(), sure);
                    return (model, shadow);
                })
                .collect(),
        };
    }

    fn resolver(&self, hierarchy: Hierarchy<'_>, model: &str) -> Option<Shadow> {
        return self
            .resolvers
            .iter()
            .filter(|(registered, _)| {
                return registered
                    .as_deref()
                    .is_none_or(|registered| return hierarchy.is(model, registered));
            })
            .map(|(_, shadow)| return *shadow)
            .max();
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ScopeCall {
    owner: String,
    name: String,
    declared: Declared,
    shadows: Shadows,
}

fn best(classes: &Classes, each: impl Fn(&str) -> Option<Resolution>) -> Option<Resolution> {
    return classes
        .known()
        .iter()
        .filter_map(|class| return each(class))
        .min()
        .or_else(|| return classes.is_open().then_some(Resolution::ByName));
}

fn builder_of(hierarchy: Hierarchy<'_>, model: &str) -> String {
    return hierarchy
        .codebase()
        .get_declaring_method(model.as_bytes(), NEW_QUERY.as_bytes())
        .and_then(|query| return query.return_type_metadata.as_ref())
        .and_then(|returned| {
            return returned.type_union.types.iter().find_map(|atomic| {
                return match atomic {
                    TAtomic::Object(TObject::Named(named)) => Some(named.name.to_string()),
                    _ => None,
                };
            });
        })
        .unwrap_or_else(|| return BUILDER.to_owned());
}

impl ScopeCall {
    pub(crate) fn name(&self) -> &str {
        return &self.name;
    }

    fn owned_by(&self, hierarchy: Hierarchy<'_>, model: &str) -> bool {
        if !hierarchy.exists(&self.owner) || !hierarchy.exists(model) {
            return false;
        }
        if hierarchy.is_trait(&self.owner) {
            return hierarchy.uses_trait(model, &self.owner);
        }
        return hierarchy.is(model, &self.owner);
    }

    fn handled(&self, hierarchy: Hierarchy<'_>, class: &str, scope: Option<&str>) -> bool {
        return serves(hierarchy, Magic::Call, class, &self.name, scope);
    }

    fn builder_call(
        &self,
        hierarchy: Hierarchy<'_>,
        builder: &str,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        if self.handled(hierarchy, builder, scope) {
            return None;
        }
        return Shadow::past(self.shadows.builder);
    }

    fn model_query(
        &self,
        hierarchy: Hierarchy<'_>,
        model: &str,
        caller: &str,
    ) -> Option<Resolution> {
        return self.builder_call(hierarchy, &builder_of(hierarchy, model), Some(caller));
    }

    fn model_call(&self, hierarchy: Hierarchy<'_>, model: &str) -> Option<Resolution> {
        if MODEL_CALLS.contains(&self.name.as_str()) {
            return None;
        }
        let resolved = Shadow::past(self.shadows.resolver(hierarchy, model))?;
        let through = self
            .name
            .strip_prefix(THROUGH)
            .and_then(lowered_first)
            .is_some_and(|relation| {
                return real_method(hierarchy.codebase(), model, &relation).is_some();
            });
        if through {
            return None;
        }
        return self
            .model_query(hierarchy, model, MODEL)
            .map(|queried| return queried.max(resolved));
    }

    fn model_receives(
        &self,
        hierarchy: Hierarchy<'_>,
        model: &str,
        calling: Calling,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        if !self.owned_by(hierarchy, model) || self.handled(hierarchy, model, scope) {
            return None;
        }
        if calling == Calling::Class {
            if self.declared == Declared::Attributed {
                return self.model_query(hierarchy, model, MODEL);
            }
            if self.handled(hierarchy, model, Some(MODEL)) {
                return None;
            }
        }
        return self.model_call(hierarchy, model);
    }

    fn through(
        &self,
        hierarchy: Hierarchy<'_>,
        receiver: &str,
        calling: Calling,
        query: &Classes,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        if !hierarchy.exists(receiver) {
            return None;
        }
        if hierarchy.is(receiver, MODEL) {
            return self.model_receives(hierarchy, receiver, calling, scope);
        }
        if calling == Calling::Class {
            return None;
        }
        if hierarchy.is(receiver, BUILDER) {
            let called = self.builder_call(hierarchy, receiver, scope)?;
            return best(query, |model| {
                return self.owned_by(hierarchy, model).then_some(called);
            });
        }
        if hierarchy.is(receiver, RELATION) {
            if self.handled(hierarchy, receiver, scope) {
                return None;
            }
            let related = Shadow::past(self.shadows.relation)?;
            return best(query, |model| {
                if !self.owned_by(hierarchy, model) {
                    return None;
                }
                return self
                    .model_query(hierarchy, model, RELATION)
                    .map(|queried| return queried.max(related));
            });
        }
        return None;
    }

    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        member: &str,
        calling: Calling,
        receivers: &Classes,
        query: &Classes,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        if !member.eq_ignore_ascii_case(&self.name) {
            return None;
        }
        return best(receivers, |receiver| {
            return self.through(hierarchy, receiver, calling, query, scope);
        });
    }
}

fn eloquent_event(name: &str) -> Option<(&str, &str)> {
    let rest = name.strip_prefix(ELOQUENT_PREFIX)?;
    return rest.split_once(ELOQUENT_SEPARATOR);
}

fn listened_model_events(
    framework: Framework<'_>,
    listens: &[(Event, Resolution)],
) -> Vec<ModelEvent> {
    let mut models: Option<Vec<String>> = None;
    let mut found = Vec::new();
    for (event, resolution) in listens {
        match event {
            Event::Named(name) => {
                if let Some((fired, model)) = eloquent_event(name) {
                    found.extend(model_event(
                        model.to_owned(),
                        &[fired.to_owned()],
                        *resolution,
                    ));
                }
            }
            Event::Pattern(pattern) => {
                let models = models.get_or_insert_with(|| return models_of(framework.codebase()));
                for model in models.iter() {
                    let fired: Vec<String> = model_event_names()
                        .filter(|fired| {
                            let name =
                                format!("{ELOQUENT_PREFIX}{fired}{ELOQUENT_SEPARATOR}{model}");
                            return matches_pattern(pattern, &name);
                        })
                        .map(str::to_owned)
                        .collect();
                    found.extend(model_event(model.clone(), &fired, *resolution));
                }
            }
            Event::Any => {
                let fired: Vec<String> = model_event_names().map(str::to_owned).collect();
                found.extend(model_event(base_model(), &fired, Resolution::ByName));
            }
            Event::Class(_) => {}
        }
    }
    return found;
}

fn model_hooks(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let mut events =
        framework
            .hooks
            .model_events(member.class, member.method, &member.access, |event_class| {
                return framework.heard_as(&member.listens, event_class);
            });
    events.extend(listened_model_events(framework, &member.listens));
    return events
        .into_iter()
        .map(|event| {
            let occasions = [(Side::Instance, event.instance), (Side::Query, event.query)]
                .into_iter()
                .filter(|(_, members)| return !members.is_empty())
                .map(|(side, members)| {
                    return Occasion::Call {
                        side,
                        class: event.model.clone(),
                        members,
                    };
                })
                .collect();
            return Trigger {
                cause: Cause::ModelHook(event.model),
                occasions,
                resolution: event.resolution,
            };
        })
        .collect();
}

fn scopes(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    if member.access != Access::Shared
        || !hierarchy.is(member.class, MODEL) && !hierarchy.is_trait(member.class)
    {
        return Vec::new();
    }
    let Some(found) = hierarchy
        .codebase()
        .get_declaring_method(member.class.as_bytes(), member.method.as_bytes())
        .and_then(eloquent::scope)
    else {
        return Vec::new();
    };
    return vec![Trigger {
        cause: Cause::Scope,
        occasions: vec![Occasion::Scope(ScopeCall {
            owner: member.class.to_owned(),
            shadows: Shadows::of(framework, &found.name),
            name: found.name,
            declared: found.declared,
        })],
        resolution: Resolution::Typed,
    }];
}
