mod rules;

use std::borrow::Cow;
use std::collections::BTreeMap;

use crate::eloquent::Implied;
use crate::facts::Passed;
use crate::hierarchy::Hierarchy;
use crate::laravel::matches_pattern;
use crate::routes::Route;
use crate::sites::{Arity, Calling};
use crate::target::{Resolution, Target};
use crate::types::Classes;

use rules::{AbilityCheck, DataUse, ModelUse, Registered, RouteUse, ScopeCall, ViewUse};
pub(crate) use rules::{
    COLLECTS_RESOURCES, Framework, HANDINGS, Invocation, RULES, Recipient, VALIDATING, invocation,
    passes, responds, returned_rules, returns, routed, validation,
};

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
    Job,
    Rule,
    View,
    Livewire,
}

impl Channel {
    pub(crate) const fn names_objects(self) -> bool {
        return matches!(self, Self::Event);
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Creation {
    Runs { class: String, method: String },
    Heard(Event),
}

impl Creation {
    fn creates(&self, hierarchy: Hierarchy<'_>, created: &str) -> bool {
        return match self {
            Self::Runs { class, method } => {
                hierarchy.is(created, class)
                    && hierarchy
                        .codebase()
                        .get_declaring_method_class(created.as_bytes(), method.as_bytes())
                        .is_some_and(|declaring| {
                            return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                        })
            }
            Self::Heard(event) => event.hears(hierarchy, created),
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Moment {
    Resolved,
    Thrown,
    Reported,
    Responded,
    Collected,
}

impl Moment {
    pub(crate) const fn words(self) -> &'static [&'static str] {
        return match self {
            Self::Resolved => &[],
            Self::Thrown => &["throw", "throw_if", "throw_unless"],
            Self::Reported => &["report", "report_if", "report_unless"],
            Self::Responded => &["return", "fn", "abort", "abort_if", "abort_unless"],
            Self::Collected => &["toresourcecollection"],
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Whose {
    Instance(Creation),
    Kind(String),
    Any,
}

impl Whose {
    fn meets(
        &self,
        hierarchy: Hierarchy<'_>,
        moment: Moment,
        occurrence: &Occurrence<'_>,
    ) -> Option<Resolution> {
        let Occurrence::Met {
            moment: met,
            classes,
            resolution,
        } = occurrence
        else {
            return None;
        };
        if moment != *met {
            return None;
        }
        let reached = match self {
            Self::Any => Some(Resolution::Typed),
            Self::Instance(creation) => classes.matching(|class| {
                return hierarchy.exists(class) && creation.creates(hierarchy, class);
            }),
            Self::Kind(kind) => classes.matching(|class| {
                return hierarchy.exists(class)
                    && hierarchy.exists(kind)
                    && hierarchy.is(class, kind);
            }),
        };
        return reached.map(|reached| return reached.max(*resolution));
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Occasion {
    Creation(Creation),
    Meets {
        moment: Moment,
        whose: Whose,
    },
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
    Passed(Passing),
    Ability(AbilityCheck),
    Model(ModelUse),
    Data(DataUse),
    View(ViewUse),
    Registered(Registered),
    Requested(RouteUse),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Items {
    Value,
    Each,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Edge {
    Class,
    Object,
    Both,
}

impl Edge {
    pub(crate) const fn opens(self, call: Option<Calling>) -> bool {
        return match (self, call) {
            (Self::Class, Some(Calling::Object)) | (Self::Object, Some(Calling::Class)) => false,
            (
                Self::Class | Self::Object | Self::Both,
                Some(Calling::Class | Calling::Object) | None,
            ) => true,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Passing {
    pub(crate) class: String,
    pub(crate) edge: Edge,
    pub(crate) members: Vec<String>,
    pub(crate) at: At,
    pub(crate) passed: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum At {
    Argument(usize, Items),
    Origin,
}

pub(crate) struct Passes<'r> {
    pub(crate) member: &'r str,
    pub(crate) receivers: &'r Classes,
    pub(crate) calling: Calling,
    pub(crate) arguments: &'r [Passed],
    pub(crate) arity: Arity,
    pub(crate) within: Option<&'r str>,
    pub(crate) origin: Option<&'r Classes>,
}

impl Passing {
    fn reached(&self, hierarchy: Hierarchy<'_>, passes: &Passes<'_>) -> Option<Resolution> {
        if !self.edge.opens(Some(passes.calling))
            || !self
                .members
                .iter()
                .any(|name| return name.eq_ignore_ascii_case(passes.member))
        {
            return None;
        }
        let called = any_is(hierarchy, passes.receivers, &self.class)?;
        let unknown = Classes::unknown();
        let classes = match self.at {
            At::Argument(position, items) => {
                let argument = passes.arguments.get(position)?;
                match items {
                    Items::Value => &argument.classes,
                    Items::Each => &argument.each,
                }
            }
            At::Origin => passes.origin.unwrap_or(&unknown),
        };
        let reached = any_is(hierarchy, classes, &self.passed)?;
        if called.unknown().is_some() && reached.unknown().is_some() {
            return None;
        }
        return Some(reached.max(called));
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Cause {
    Job,
    Command(String),
    Listener(Event),
    ModelHook(String),
    Scope,
    Lifecycle,
    Message,
    Ability,
    Implicit,
    Request,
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
                    | Occasion::Meets { .. }
                    | Occasion::Naming { .. }
                    | Occasion::Scope(_)
                    | Occasion::Passed(_)
                    | Occasion::Ability(_)
                    | Occasion::Model(_)
                    | Occasion::Data(_)
                    | Occasion::View(_)
                    | Occasion::Registered(_)
                    | Occasion::Requested(_) => None,
                };
            })
            .flatten()
            .cloned()
            .collect();
    }
}

pub(crate) enum Occurrence<'r> {
    Created(Cow<'r, [String]>),
    Passed(Passes<'r>),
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
    Met {
        moment: Moment,
        classes: Cow<'r, Classes>,
        resolution: Resolution,
    },
    Implied(&'r Implied),
    Read {
        member: &'r str,
        receivers: &'r Classes,
    },
    Forwarded {
        member: &'r str,
        receivers: &'r Classes,
        calling: Calling,
    },
    Requested(BTreeMap<Route, Resolution>),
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

fn passed_reached(
    occasion: &Occasion,
    hierarchy: Hierarchy<'_>,
    passes: &Passes<'_>,
    scope: Option<&str>,
) -> Option<Resolution> {
    return match occasion {
        Occasion::Passed(passing) => passing.reached(hierarchy, passes),
        Occasion::Ability(check) => check.reached(hierarchy, passes, scope),
        Occasion::Creation(_)
        | Occasion::Meets { .. }
        | Occasion::Call { .. }
        | Occasion::Naming { .. }
        | Occasion::Scope(_)
        | Occasion::Model(_)
        | Occasion::Data(_)
        | Occasion::View(_)
        | Occasion::Registered(_)
        | Occasion::Requested(_) => None,
    };
}

pub(crate) struct Armed {
    pub(crate) target: String,
    trigger: Trigger,
}

impl Armed {
    pub(crate) fn new(target: &Target, trigger: Trigger) -> Self {
        return Self {
            target: target.to_string(),
            trigger,
        };
    }

    pub(crate) fn occasions(&self) -> &[Occasion] {
        return &self.trigger.occasions;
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
                .any(|created| return creation.creates(hierarchy, created))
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
            (Occasion::Passed(_) | Occasion::Ability(_), Occurrence::Passed(passes)) => {
                passed_reached(occasion, hierarchy, passes, scope)
                    .map(|reached| return reached.max(resolution))
            }
            (Occasion::Model(model), _) => model
                .reached(hierarchy, occurrence)
                .map(|reached| return reached.max(resolution)),
            (Occasion::Data(data), _) => data
                .reached(hierarchy, occurrence, scope)
                .map(|reached| return reached.max(resolution)),
            (Occasion::View(view), _) => view
                .reached(hierarchy, occurrence)
                .map(|reached| return reached.max(resolution)),
            (Occasion::Registered(registered), _) => registered
                .reached(hierarchy, occurrence)
                .map(|reached| return reached.max(resolution)),
            (Occasion::Requested(requested), _) => requested
                .reached(occurrence)
                .map(|reached| return reached.max(resolution)),
            (Occasion::Meets { moment, whose }, _) => whose
                .meets(hierarchy, *moment, occurrence)
                .map(|reached| return reached.max(resolution)),
            (
                Occasion::Creation(_)
                | Occasion::Call { .. }
                | Occasion::Naming { .. }
                | Occasion::Scope(_)
                | Occasion::Passed(_)
                | Occasion::Ability(_),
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
