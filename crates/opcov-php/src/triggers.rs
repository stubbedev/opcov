mod rules;

use std::borrow::Cow;

use crate::hierarchy::Hierarchy;
use crate::laravel::matches_pattern;
use crate::sites::Calling;
use crate::target::{Resolution, Target};
use crate::types::Classes;

pub(crate) use rules::Framework;
use rules::ScopeCall;

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Event {
    Class(String),
    Named(String),
    Pattern(String),
    Any,
}

impl Event {
    pub(crate) fn name(&self) -> Option<&str> {
        return match self {
            Self::Class(name) | Self::Named(name) | Self::Pattern(name) => Some(name),
            Self::Any => None,
        };
    }

    const fn heard_on_creation(&self) -> bool {
        return matches!(self, Self::Class(_) | Self::Pattern(_));
    }

    fn hears(&self, hierarchy: Hierarchy<'_>, name: &str) -> bool {
        return match self {
            Self::Class(class) => {
                name.eq_ignore_ascii_case(class)
                    || hierarchy.codebase().interface_exists(class.as_bytes())
                        && hierarchy.exists(name)
                        && hierarchy.is(name, class)
            }
            Self::Named(named) => named == name,
            Self::Pattern(pattern) => matches_pattern(pattern, name),
            Self::Any => true,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Side {
    Instance,
    Query,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Channel {
    Command,
    Event,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Creation {
    Runs,
    Heard(Event),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Occasion {
    Creation(Creation),
    Call {
        side: Side,
        class: String,
        members: Vec<String>,
    },
    Naming {
        channel: Channel,
        event: Event,
    },
    Scope(ScopeCall),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Cause {
    Job,
    Command(String),
    Listener(Event),
    ModelHook(String),
    Scope,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Trigger {
    pub(crate) cause: Cause,
    pub(crate) occasions: Vec<Occasion>,
    pub(crate) resolution: Resolution,
}

impl Trigger {
    pub(crate) fn members(&self, wanted: Side) -> Vec<String> {
        return self
            .occasions
            .iter()
            .filter_map(|occasion| {
                return match occasion {
                    Occasion::Call { side, members, .. } if *side == wanted => Some(members),
                    Occasion::Call { .. }
                    | Occasion::Creation(_)
                    | Occasion::Naming { .. }
                    | Occasion::Scope(_) => None,
                };
            })
            .flatten()
            .cloned()
            .collect();
    }
}

pub(crate) enum Occurrence<'r> {
    Created(Cow<'r, [String]>),
    Called {
        member: &'r str,
        calling: Calling,
        receivers: &'r Classes,
        query: &'r Classes,
    },
    Named {
        channel: Channel,
        names: Cow<'r, [String]>,
        resolution: Resolution,
    },
}

pub(crate) fn any_is(
    hierarchy: Hierarchy<'_>,
    classes: &Classes,
    class: &str,
) -> Option<Resolution> {
    let target_is_trait = hierarchy.is_trait(class);
    return classes.matching(|candidate| {
        return hierarchy.exists(class)
            && hierarchy.exists(candidate)
            && if target_is_trait {
                hierarchy.uses_trait(candidate, class)
            } else {
                hierarchy.is(candidate, class)
            };
    });
}

pub(crate) struct Armed {
    pub(crate) target: String,
    class: String,
    method: String,
    trigger: Trigger,
}

impl Armed {
    pub(crate) fn new(target: &Target, class: &str, trigger: Trigger) -> Self {
        return Self {
            target: target.to_string(),
            class: class.to_owned(),
            method: target.member.clone(),
            trigger,
        };
    }

    pub(crate) fn occasions(&self) -> &[Occasion] {
        return &self.trigger.occasions;
    }

    fn runs_on(&self, hierarchy: Hierarchy<'_>, created: &str) -> bool {
        return hierarchy.is(created, &self.class)
            && hierarchy
                .codebase()
                .get_declaring_method_class(created.as_bytes(), self.method.as_bytes())
                .is_some_and(|declaring| {
                    return declaring
                        .as_bytes()
                        .eq_ignore_ascii_case(self.class.as_bytes());
                });
    }

    fn occasion_reached(
        &self,
        hierarchy: Hierarchy<'_>,
        occasion: &Occasion,
        occurrence: &Occurrence<'_>,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        let resolution = self.trigger.resolution;
        return match (occasion, occurrence) {
            (Occasion::Creation(creation), Occurrence::Created(classes)) => classes
                .iter()
                .filter(|created| return hierarchy.exists(created))
                .any(|created| {
                    return match creation {
                        Creation::Runs => self.runs_on(hierarchy, created),
                        Creation::Heard(event) => event.hears(hierarchy, created),
                    };
                })
                .then_some(resolution),
            (
                Occasion::Call {
                    side,
                    class,
                    members,
                },
                Occurrence::Called {
                    member,
                    calling,
                    receivers,
                    query,
                },
            ) => {
                if !members
                    .iter()
                    .any(|name| return name.eq_ignore_ascii_case(member))
                {
                    return None;
                }
                let on = match (side, calling) {
                    (Side::Instance, Calling::Object) => *receivers,
                    (Side::Instance, Calling::Class) => return None,
                    (Side::Query, _) => *query,
                };
                any_is(hierarchy, on, class).map(|reached| return reached.max(resolution))
            }
            (
                Occasion::Naming { channel, event },
                Occurrence::Named {
                    channel: named,
                    names,
                    resolution: naming,
                },
            ) => {
                if *channel != *named {
                    return None;
                }
                if *event == Event::Any {
                    return Some(Resolution::ByName);
                }
                names
                    .iter()
                    .any(|name| return event.hears(hierarchy, name))
                    .then(|| return (*naming).max(resolution))
            }
            (
                Occasion::Scope(call),
                Occurrence::Called {
                    member,
                    calling,
                    receivers,
                    query,
                },
            ) => call
                .reached(hierarchy, member, *calling, receivers, query, scope)
                .map(|reached| return reached.max(resolution)),
            (
                Occasion::Creation(_)
                | Occasion::Call { .. }
                | Occasion::Naming { .. }
                | Occasion::Scope(_),
                _,
            ) => None,
        };
    }

    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        occurrence: &Occurrence<'_>,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        return self
            .trigger
            .occasions
            .iter()
            .filter_map(|occasion| {
                return self.occasion_reached(hierarchy, occasion, occurrence, scope);
            })
            .min();
    }
}
