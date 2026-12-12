use std::collections::BTreeSet;

use super::events::heard;
use super::{Feature, Framework, Member, same};
use crate::facts::NEW;
use crate::hierarchy::Hierarchy;
use crate::laravel::{
    Chosen, ExceptionHandling as Handling, Family, Loading, Reach, Reached, Selection, Stores,
    mixed_in, store,
};
use crate::sites::Arity;
use crate::syntax::short_name;
use crate::target::Resolution;
use crate::triggers::{
    At, Cause, Channel, Creation, Edge, Event, Items, Moment, Occasion, Occurrence, Passes,
    Passing, Trigger, Whose, any_is,
};
use crate::types::{Classes, literal_strings};

const MIXIN: &str = "mixin";
const REROUTING: Edge = Edge::Object;
const MACRO: Edge = Edge::Both;
const MAGIC: [&str; 2] = ["__call", "__callStatic"];
const REPORTED: &[Moment] = &[Moment::Thrown, Moment::Reported];
const RENDERED: &[Moment] = &[Moment::Thrown];

pub(super) static FEATURE: Feature = Feature {
    rules: &[registered],
    creators: &[],
    callers: &[],
};

pub(super) fn passes(member: &str) -> bool {
    return same(member, MIXIN) || Family::selector(member);
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Aliases(BTreeSet<String>);

impl Aliases {
    fn contains(&self, class: &str) -> bool {
        return self.0.contains(&class.to_ascii_lowercase());
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Registered {
    Macro {
        name: Option<String>,
        stores: Stores,
        aliases: Aliases,
    },
    Selected {
        selection: Selection,
        aliases: Aliases,
        edge: Edge,
    },
}

fn stored(hierarchy: Hierarchy<'_>, stores: &Stores, class: &str) -> bool {
    let Some(found) = store(hierarchy, class) else {
        return false;
    };
    return match stores {
        Stores::Known(stores) => stores.iter().any(|known| return same(known, &found)),
        Stores::Any => true,
    };
}

fn known(classes: &Classes, reaches: impl Fn(&str) -> bool) -> bool {
    return classes.known().iter().any(|class| return reaches(class));
}

fn chosen(selection: &Selection, wanted: &[String]) -> Option<Resolution> {
    return match &selection.chosen {
        Chosen::Every(resolution) => Some(*resolution),
        Chosen::Any => Some(Resolution::ByName),
        Chosen::Named(instances) => instances
            .iter()
            .filter(|(instance, _)| return wanted.iter().any(|name| return name == instance))
            .map(|(_, resolution)| return *resolution)
            .min(),
    };
}

fn anything(selection: &Selection) -> Option<Resolution> {
    let named = match &selection.chosen {
        Chosen::Every(_) | Chosen::Any => true,
        Chosen::Named(named) => !named.is_empty(),
    };
    return (named || selection.default.is_some()).then_some(Resolution::ByName);
}

impl Registered {
    fn manages(
        hierarchy: Hierarchy<'_>,
        selection: &Selection,
        aliases: &Aliases,
        class: &str,
    ) -> bool {
        return aliases.contains(class)
            || hierarchy.exists(class)
                && selection.managers.iter().any(|manager| {
                    return hierarchy.exists(manager) && hierarchy.is(class, manager);
                });
    }

    fn passed(
        selection: &Selection,
        aliases: &Aliases,
        hierarchy: Hierarchy<'_>,
        passes: &Passes<'_>,
        edge: Edge,
    ) -> Option<Resolution> {
        let family = selection.family;
        if !edge.opens(Some(passes.calling))
            || !family.selects(passes.member)
            || !known(passes.receivers, |class| {
                return Self::manages(hierarchy, selection, aliases, class);
            })
        {
            return None;
        }
        return match (passes.arguments.first(), passes.arity) {
            (None, Arity::Exact) => selection.default,
            (None, Arity::AtLeast) => anything(selection),
            (Some(first), _) if first.strings.is_empty() => anything(selection),
            (Some(first), _) => chosen(selection, &first.strings),
        };
    }

    fn connected(
        selection: &Selection,
        hierarchy: Hierarchy<'_>,
        created: &[String],
    ) -> Option<Resolution> {
        let jobs = selection.family.jobs?;
        let codebase = hierarchy.codebase();
        return created
            .iter()
            .filter(|class| {
                return hierarchy.exists(class)
                    && codebase.class_implements(class.as_bytes(), jobs.queued.as_bytes());
            })
            .filter_map(|class| {
                let connection: Vec<String> = codebase
                    .get_declaring_property(class.as_bytes(), jobs.property.as_bytes())
                    .and_then(|property| return property.default_type_metadata.as_ref())
                    .map_or_else(Vec::new, |default| {
                        return literal_strings(&default.type_union);
                    });
                return if connection.is_empty() {
                    selection.default
                } else {
                    chosen(selection, &connection)
                };
            })
            .min();
    }

    fn rerouted(
        selection: &Selection,
        hierarchy: Hierarchy<'_>,
        passes: &Passes<'_>,
    ) -> Option<Resolution> {
        let jobs = selection.family.jobs?;
        if !REROUTING.opens(Some(passes.calling))
            || !jobs
                .choosers
                .iter()
                .any(|chooser| return same(chooser, passes.member))
        {
            return None;
        }
        jobs.chained
            .iter()
            .find_map(|chained| return any_is(hierarchy, passes.receivers, chained))?;
        return match passes.arguments.first() {
            Some(first) if !first.strings.is_empty() => chosen(selection, &first.strings),
            Some(_) | None => anything(selection),
        };
    }

    fn defaulted(
        selection: &Selection,
        aliases: &Aliases,
        hierarchy: Hierarchy<'_>,
        receivers: &Classes,
    ) -> Option<Resolution> {
        return known(receivers, |class| {
            return Self::manages(hierarchy, selection, aliases, class);
        })
        .then_some(selection.default)
        .flatten();
    }

    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        occurrence: &Occurrence<'_>,
    ) -> Option<Resolution> {
        return match (self, occurrence) {
            (
                Self::Macro {
                    name,
                    stores,
                    aliases,
                },
                Occurrence::Forwarded {
                    member,
                    receivers,
                    calling,
                },
            ) if MACRO.opens(Some(*calling)) => forwarded(
                hierarchy,
                name.as_deref(),
                stores,
                aliases,
                member,
                receivers,
            ),
            (
                Self::Selected {
                    selection,
                    aliases,
                    edge,
                },
                Occurrence::Passed(passes),
            ) => Self::passed(selection, aliases, hierarchy, passes, *edge)
                .or_else(|| return Self::rerouted(selection, hierarchy, passes)),
            (Self::Selected { selection, .. }, Occurrence::Created(created)) => {
                Self::connected(selection, hierarchy, created)
            }
            (
                Self::Selected {
                    selection,
                    aliases,
                    edge,
                },
                Occurrence::Called {
                    member,
                    calling,
                    receivers,
                    ..
                },
            ) if edge.opens(Some(*calling))
                && selection
                    .fixed
                    .iter()
                    .any(|(fixed, _)| return same(fixed, member)) =>
            {
                known(receivers, |class| {
                    return Self::manages(hierarchy, selection, aliases, class);
                })
                .then(|| {
                    return selection
                        .fixed
                        .iter()
                        .filter(|(fixed, _)| return same(fixed, member))
                        .map(|(_, resolution)| return *resolution)
                        .min();
                })
                .flatten()
            }
            (
                Self::Selected {
                    selection,
                    aliases,
                    edge,
                },
                Occurrence::Called {
                    member,
                    calling,
                    receivers,
                    ..
                },
            ) if edge.opens(Some(*calling)) && selection.family.forwards(member) => {
                Self::defaulted(selection, aliases, hierarchy, receivers)
            }
            (
                Self::Selected {
                    selection,
                    aliases,
                    edge,
                },
                Occurrence::Forwarded {
                    member,
                    receivers,
                    calling,
                },
            ) if edge.opens(Some(*calling)) && !selection.family.selects(member) => {
                Self::defaulted(selection, aliases, hierarchy, receivers)
            }
            (Self::Macro { .. } | Self::Selected { .. }, _) => None,
        };
    }
}

fn forwarded(
    hierarchy: Hierarchy<'_>,
    name: Option<&str>,
    stores: &Stores,
    aliases: &Aliases,
    member: &str,
    receivers: &Classes,
) -> Option<Resolution> {
    let named = match name {
        Some(name) if name == member => Resolution::Typed,
        Some(_) => return None,
        None => Resolution::ByName,
    };
    return receivers
        .matching(|class| {
            return aliases.contains(class)
                || stored(hierarchy, stores, class)
                || mixed_in(hierarchy, class)
                    .iter()
                    .any(|mixin| return stored(hierarchy, stores, mixin));
        })
        .map(|reached| return reached.max(named));
}

impl Framework<'_> {
    fn aliases(self, reaches: impl Fn(&str) -> bool) -> Aliases {
        return Aliases(self.registrations.aliases(self.hierarchy, reaches));
    }

    fn selected(self, selection: &Selection) -> Occasion {
        let hierarchy = self.hierarchy;
        return Occasion::Registered(Registered::Selected {
            selection: selection.clone(),
            aliases: self.aliases(|class| {
                return hierarchy.exists(class)
                    && selection.managers.iter().any(|manager| {
                        return hierarchy.exists(manager) && hierarchy.is(class, manager);
                    });
            }),
            edge: Edge::Both,
        });
    }

    fn occasions(self, reached: &Reached) -> Vec<Trigger> {
        if let Some(changed) = self.changed
            && let Some(callable) = reached.callable
            && !callable.touches(changed)
        {
            return Vec::new();
        }
        let trigger = |occasions: Vec<Occasion>| {
            return Trigger {
                cause: Cause::Implicit,
                occasions,
                resolution: reached.resolution,
            };
        };
        let hierarchy = self.hierarchy;
        return match &reached.reach {
            Reach::Provider {
                loading: Loading::Deferred { services, events },
                ..
            } => {
                let resolved = services.iter().flatten().map(|service| {
                    return Occasion::Meets {
                        moment: Moment::Resolved,
                        whose: Whose::Kind(service.clone()),
                    };
                });
                let fired = events.iter().flat_map(|event| {
                    let named = if hierarchy.exists(event) {
                        Event::Class(event.clone())
                    } else {
                        Event::Named(event.clone())
                    };
                    let created = matches!(named, Event::Class(_))
                        .then(|| return Occasion::Creation(Creation::Heard(named.clone())));
                    return created.into_iter().chain(std::iter::once(Occasion::Naming {
                        channel: Channel::Event,
                        event: named,
                    }));
                });
                let occasions: Vec<Occasion> = resolved.chain(fired).collect();
                if occasions.is_empty() {
                    Vec::new()
                } else {
                    vec![trigger(occasions)]
                }
            }
            Reach::Provider { .. } => Vec::new(),
            Reach::Macro { stores, name } => {
                vec![trigger(vec![Occasion::Registered(Registered::Macro {
                    name: name.clone(),
                    stores: stores.clone(),
                    aliases: self.aliases(|class| return stored(hierarchy, stores, class)),
                })])]
            }
            Reach::Mixed { holder, mixin } => vec![trigger(vec![Occasion::Passed(Passing {
                class: holder.clone(),
                edge: Edge::Class,
                members: vec![MIXIN.to_owned()],
                at: At::Argument(0, Items::Value),
                passed: mixin.clone(),
            })])],
            Reach::Driver { selection, .. } | Reach::Configured { selection, .. } => {
                vec![trigger(vec![self.selected(selection)])]
            }
            Reach::Listens { event, .. } => {
                let event = if hierarchy.exists(event) {
                    Event::Class(event.clone())
                } else {
                    Event::Named(event.clone())
                };
                heard(&[(event, reached.resolution)])
            }
            Reach::Exception { handling, handled } => {
                let moments = match handling {
                    Handling::Report | Handling::Both => REPORTED,
                    Handling::Render => RENDERED,
                };
                let whose: Vec<Whose> = handled.as_ref().map_or_else(
                    || return vec![Whose::Any],
                    |classes| {
                        return classes
                            .iter()
                            .map(|class| return Whose::Kind(class.clone()))
                            .collect();
                    },
                );
                vec![trigger(
                    moments
                        .iter()
                        .flat_map(|moment| {
                            return whose.iter().map(|whose| {
                                return Occasion::Meets {
                                    moment: *moment,
                                    whose: whose.clone(),
                                };
                            });
                        })
                        .collect(),
                )]
            }
        };
    }

    pub(super) fn registered_needles(registered: &Registered) -> Vec<String> {
        let mut needles: Vec<String> = match registered {
            Registered::Macro {
                name: Some(name), ..
            } => std::iter::once(name.as_str())
                .chain(MAGIC)
                .map(str::to_owned)
                .collect(),
            Registered::Macro {
                name: None,
                stores: Stores::Known(stores),
                ..
            } => stores
                .iter()
                .map(|store| return short_name(store))
                .chain(MAGIC)
                .map(str::to_owned)
                .collect(),
            Registered::Macro {
                name: None,
                stores: Stores::Any,
                ..
            } => MAGIC.map(str::to_owned).to_vec(),
            Registered::Selected { selection, .. } => selection
                .family
                .needles()
                .chain(MAGIC)
                .chain(selection.family.jobs.map(|_| return NEW))
                .map(str::to_owned)
                .chain(
                    selection
                        .managers
                        .iter()
                        .map(|manager| return short_name(manager).to_owned()),
                )
                .collect(),
        };
        let aliases = match registered {
            Registered::Macro { name: Some(_), .. } => None,
            Registered::Macro { aliases, .. } | Registered::Selected { aliases, .. } => {
                Some(aliases)
            }
        };
        needles.extend(
            aliases
                .into_iter()
                .flat_map(|aliases| return aliases.0.iter())
                .map(|alias| return short_name(alias).to_owned()),
        );
        return needles;
    }
}

pub(super) fn function_registered(framework: Framework<'_>, function: &str) -> Vec<Trigger> {
    return framework
        .registrations
        .reaching_function(function)
        .iter()
        .flat_map(|reached| return framework.occasions(reached))
        .collect();
}

fn registered(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    return framework
        .registrations
        .reaching(member.class, member.method)
        .iter()
        .flat_map(|reached| return framework.occasions(reached))
        .collect();
}
