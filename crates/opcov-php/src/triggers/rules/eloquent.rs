use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::visibility::Visibility;

use super::{Feature, Framework, Member};
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;

use super::relations::{touched, touching};
use crate::eloquent::{
    self, BUILDER, Declared, MODEL, NEW_QUERY, RELATION, Relationship, listed_strings,
    lowered_first, model_factories, property_default,
};
use crate::facts::{Magic, real_method, serves};
use crate::hierarchy::{Access, Hierarchy, Scope};
use crate::laravel::{
    Dispatches, EVENT_SERVICE_PROVIDER, ModelEvent, Observed, base_model, matches_pattern,
    model_event, model_event_names, models as models_of,
};
use crate::sites::Calling;
use crate::target::{Resolution, Unknown};
use crate::triggers::{Cause, Event, Occasion, Side, Trigger};
use crate::types::Classes;

const ELOQUENT_PREFIX: &str = "eloquent.";
const ELOQUENT_SEPARATOR: &str = ": ";
const THROUGH: &str = "through";
const OBSERVERS: &str = "$observers";
const OBSERVABLES: &str = "$observables";
const TOUCH: &str = "touch";
const CREATE: &str = "create";
const FACTORY_CREATES: [&str; 4] = ["create", "createOne", "createMany", "lazy"];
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
            (None, _)
            | (Some(_), Resolution::Dispatched | Resolution::ByName | Resolution::Unresolved(_)) => {
                Self::Possible
            }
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
        let macros = framework
            .hooks
            .registrations()
            .macros_naming(name, |mixin| {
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
        .or_else(|| {
            return classes
                .is_open()
                .then_some(Resolution::Unresolved(Unknown::Receiver));
        });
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
        return serves(hierarchy, Magic::Call, class, &self.name, Scope::of(scope));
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

fn provided_observers(framework: Framework<'_>, observer: &str) -> Vec<String> {
    let codebase = framework.codebase();
    let mut models = Vec::new();
    for provider in codebase
        .all_class_like_descendants
        .get(&eloquent::key(EVENT_SERVICE_PROVIDER))
        .into_iter()
        .flatten()
        .filter_map(|provider| return codebase.get_class_like(provider.as_bytes()))
    {
        let provider = provider.original_name.to_string();
        let Some(observers) = property_default(codebase, &provider, OBSERVERS) else {
            continue;
        };
        for atomic in observers.types.iter() {
            let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
                continue;
            };
            for (key, (_, registered)) in keyed
                .known_items
                .iter()
                .flat_map(|known| return known.iter())
            {
                let model = match key {
                    ArrayKey::String(model) => model.to_string(),
                    ArrayKey::ClassLikeConstant {
                        class_like_name,
                        constant_name,
                    } if constant_name.as_bytes().eq_ignore_ascii_case(b"class") => {
                        class_like_name.to_string()
                    }
                    ArrayKey::Integer(_) | ArrayKey::ClassLikeConstant { .. } => continue,
                };
                if listed_strings(registered).iter().any(|registered| {
                    return registered
                        .trim_start_matches('\\')
                        .eq_ignore_ascii_case(observer);
                }) {
                    models.push(model);
                }
            }
        }
    }
    models.sort();
    models.dedup();
    return models;
}

fn hooked_events(framework: Framework<'_>, member: &Member<'_>) -> Vec<ModelEvent> {
    let mut events =
        framework
            .hooks
            .model_events(member.class, member.method, &member.access, |event_class| {
                return framework.heard_as(&member.listens, event_class);
            });
    events.extend(listened_model_events(framework, &member.listens));
    if member.access == Access::Shared {
        events.extend(
            provided_observers(framework, member.class)
                .into_iter()
                .filter_map(|model| {
                    return model_event(model, &[member.method.to_owned()], Resolution::Typed);
                }),
        );
    }
    for (model, fired) in framework
        .hooks
        .models()
        .registered_events(member.class, member.method)
    {
        events.extend(model_event(model, &fired, Resolution::Typed));
    }
    events.extend(custom_events(framework, member));
    return events;
}

fn is_default_event(event: &str) -> bool {
    return model_event_names().any(|name| return name == event);
}

fn custom_events(framework: Framework<'_>, member: &Member<'_>) -> Vec<ModelEvent> {
    let mut found = Vec::new();
    if member.access == Access::Shared && !is_default_event(member.method) {
        let mut observed = framework
            .hooks
            .observed_models(member.class, &member.access);
        observed.extend(provided_observers(framework, member.class));
        observed.sort();
        observed.dedup();
        for model in observed {
            if let Some(observable) = observable(framework, &model, member.method) {
                found.extend(fired_events(
                    framework,
                    &model,
                    member.method,
                    Dispatches::Everything,
                    observable,
                ));
            }
        }
    }
    for (event, resolution) in &member.listens {
        let Event::Named(name) = event else {
            continue;
        };
        if let Some((fired, model)) = eloquent_event(name)
            && !is_default_event(fired)
        {
            found.extend(fired_events(
                framework,
                model,
                fired,
                Dispatches::Everything,
                *resolution,
            ));
        }
    }
    for (model, event, resolution) in framework.hooks.dispatched_by(|event_class| {
        return framework.heard_as(&member.listens, event_class);
    }) {
        if !is_default_event(&event) {
            found.extend(fired_events(
                framework,
                &model,
                &event,
                Dispatches::CustomClass,
                resolution,
            ));
        }
    }
    return found;
}

fn holds(framework: Framework<'_>, model: &str, class: &str) -> bool {
    let hierarchy = framework.hierarchy;
    return hierarchy.exists(model)
        && (model.eq_ignore_ascii_case(class)
            || hierarchy.exists(class) && hierarchy.is(model, class)
            || hierarchy.uses_trait(model, class));
}

fn observable(framework: Framework<'_>, model: &str, event: &str) -> Option<Resolution> {
    if let Some(overridden) = framework.listeners.observable(model, event) {
        return match overridden {
            Observed::Listed(resolution) => Some(resolution),
            Observed::Unlisted => None,
        };
    }
    let declared =
        property_default(framework.codebase(), model, OBSERVABLES).is_some_and(|observables| {
            return listed_strings(observables)
                .iter()
                .any(|observable| return observable == event);
        });
    if declared {
        return Some(Resolution::Typed);
    }
    return framework
        .hooks
        .fired()
        .observable(|class| return holds(framework, model, class), event);
}

fn fired_events(
    framework: Framework<'_>,
    model: &str,
    event: &str,
    reached: Dispatches,
    resolution: Resolution,
) -> Vec<ModelEvent> {
    let firing = framework.hooks.fired().firing(
        |class| return holds(framework, model, class),
        event,
        reached,
    );
    return [Resolution::Typed, Resolution::ByName]
        .into_iter()
        .filter_map(|certainty| {
            let instance: Vec<String> = firing
                .iter()
                .filter(|(_, fired)| return *fired == certainty)
                .map(|(method, _)| return method.clone())
                .collect();
            return (!instance.is_empty()).then(|| {
                return ModelEvent {
                    model: model.to_owned(),
                    instance,
                    query: Vec::new(),
                    resolution: resolution.max(certainty),
                };
            });
        })
        .collect();
}

fn propagated(framework: Framework<'_>, event: &ModelEvent) -> Vec<Occasion> {
    let codebase = framework.codebase();
    let hierarchy = framework.hierarchy;
    let mut occasions = Vec::new();
    if event.instance.iter().any(|member| return member == TOUCH) {
        for child in models_of(codebase) {
            let touches_parent = touched(framework, &child).iter().any(|relation| {
                let Relationship::Typed(related) = eloquent::related(codebase, &child, relation)
                else {
                    return false;
                };
                return related.iter().any(|related| {
                    return hierarchy.exists(related) && hierarchy.is(related, &event.model);
                });
            });
            if touches_parent {
                occasions.extend(touching(&child));
            }
        }
    }
    if event.query.iter().any(|member| return member == CREATE) {
        for factory in model_factories(codebase, &event.model) {
            occasions.push(Occasion::Call {
                side: Side::Instance,
                class: factory,
                members: FACTORY_CREATES
                    .iter()
                    .map(|member| return (*member).to_owned())
                    .collect(),
            });
        }
    }
    return occasions;
}

fn model_hooks(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    return hooked_events(framework, member)
        .into_iter()
        .map(|event| {
            let mut occasions = propagated(framework, &event);
            let model = event.model.clone();
            occasions.extend(
                [(Side::Instance, event.instance), (Side::Query, event.query)]
                    .into_iter()
                    .filter(|(_, members)| return !members.is_empty())
                    .map(|(side, members)| {
                        return Occasion::Call {
                            side,
                            class: model.clone(),
                            members,
                        };
                    }),
            );
            return Trigger {
                cause: Cause::ModelHook(model),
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
