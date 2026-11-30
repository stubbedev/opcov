use std::collections::BTreeMap;

use std::collections::BTreeSet;

use mago_codex::metadata::CodebaseMetadata;
use mago_word::{ascii_lowercase_word, word};

use crate::facts::{IMPLIED, Magic, NEW, Reference, serves, short_name};
use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::{
    DISPATCHER, EVENT_FACADE, Forwards, Hooks, Listened, Listeners, ModelEvent, base_model,
    matches_pattern, model_event, model_event_names, models as models_of,
};
use crate::target::{Kind, Request, Resolution, Target};
use crate::types::{Classes, Dispatch};

const SHOULD_QUEUE: &str = "Illuminate\\Contracts\\Queue\\ShouldQueue";
const BUS_DISPATCHABLE: &str = "Illuminate\\Foundation\\Bus\\Dispatchable";
const EVENT_DISPATCHABLE: &str = "Illuminate\\Foundation\\Events\\Dispatchable";
const EVENT_HELPER: &str = "event";
const DISPATCHES: [&str; 2] = ["dispatch", "until"];
const ELOQUENT_PREFIX: &str = "eloquent.";
const ELOQUENT_SEPARATOR: &str = ": ";
const QUEUE_ENTRY_METHODS: [&str; 2] = ["handle", "failed"];
const COMMAND: &str = "Illuminate\\Console\\Command";
const COMMAND_ENTRY: &str = "handle";
const CONSTRUCTOR: &str = "__construct";
const VIA: &str = " via ";
const COMMAND_CALLERS: [(&str, &[&str]); 5] = [
    ("Illuminate\\Support\\Facades\\Artisan", &["call", "queue"]),
    ("Illuminate\\Support\\Facades\\Schedule", &["command"]),
    (
        "Illuminate\\Console\\Command",
        &["call", "callSilent", "callSilently"],
    ),
    ("Illuminate\\Contracts\\Console\\Kernel", &["call", "queue"]),
    ("Illuminate\\Console\\Scheduling\\Schedule", &["command"]),
];

pub(crate) struct Match {
    pub(crate) target: String,
    pub(crate) resolution: Resolution,
}

fn lower(text: &str) -> String {
    return text.to_ascii_lowercase();
}

struct Fired {
    target: String,
    event: ModelEvent,
}

struct Run {
    target: String,
    class: String,
    name: String,
}

struct Creation {
    class: String,
    method: String,
}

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
}

struct Heard {
    target: String,
    event: Event,
    resolution: Resolution,
}

#[derive(Debug, Default)]
pub(crate) struct Invocations {
    pub(crate) queued: bool,
    pub(crate) listens: Vec<(Event, Resolution)>,
    pub(crate) model_events: Vec<ModelEvent>,
    pub(crate) command: Option<String>,
}

#[derive(Clone, Copy)]
pub(crate) struct Framework<'c> {
    hierarchy: Hierarchy<'c>,
    codebase: &'c CodebaseMetadata,
    hooks: &'c Hooks,
    listeners: &'c Listeners,
}

fn eloquent(name: &str) -> Option<(&str, &str)> {
    let rest = name.strip_prefix(ELOQUENT_PREFIX)?;
    return rest.split_once(ELOQUENT_SEPARATOR);
}

impl<'c> Framework<'c> {
    pub(crate) const fn new(
        codebase: &'c CodebaseMetadata,
        hooks: &'c Hooks,
        listeners: &'c Listeners,
    ) -> Self {
        return Self {
            hierarchy: Hierarchy(codebase),
            codebase,
            hooks,
            listeners,
        };
    }

    fn classified(self, listened: Listened) -> Event {
        return match listened {
            Listened::Name(name) => {
                self.codebase
                    .get_class_like(name.as_bytes())
                    .map_or(Event::Named(name), |class| {
                        return Event::Class(class.original_name.to_string());
                    })
            }
            Listened::Pattern(pattern) => Event::Pattern(pattern),
            Listened::Any => Event::Any,
        };
    }

    fn hears(self, event: &Event, name: &str) -> bool {
        return match event {
            Event::Class(class) => {
                name.eq_ignore_ascii_case(class)
                    || self.codebase.interface_exists(class.as_bytes())
                        && self.hierarchy.exists(name)
                        && self.hierarchy.is(name, class)
            }
            Event::Named(named) => named == name,
            Event::Pattern(pattern) => matches_pattern(pattern, name),
            Event::Any => true,
        };
    }

    fn heard_as(self, listens: &[(Event, Resolution)], name: &str) -> Option<Resolution> {
        return listens
            .iter()
            .filter(|(event, _)| return self.hears(event, name))
            .map(|(event, resolution)| {
                return if *event == Event::Any {
                    Resolution::ByName
                } else {
                    *resolution
                };
            })
            .min();
    }

    fn listened_model_events(self, listens: &[(Event, Resolution)]) -> Vec<ModelEvent> {
        let mut models: Option<Vec<String>> = None;
        let mut found = Vec::new();
        for (event, resolution) in listens {
            match event {
                Event::Named(name) => {
                    if let Some((fired, model)) = eloquent(name) {
                        found.extend(model_event(
                            model.to_owned(),
                            &[fired.to_owned()],
                            *resolution,
                        ));
                    }
                }
                Event::Pattern(pattern) => {
                    let models = models.get_or_insert_with(|| return models_of(self.codebase));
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

    pub(crate) fn invocations(self, class: &str, method: &str) -> Invocations {
        let access = self.hierarchy.access(Kind::Method, class, method);
        let listens: Vec<(Event, Resolution)> = self
            .listeners
            .listened(self.codebase, class, method, &access)
            .into_iter()
            .map(|(listened, resolution)| return (self.classified(listened), resolution))
            .collect();
        let mut model_events = self
            .hooks
            .model_events(class, method, &access, |event_class| {
                return self.heard_as(&listens, event_class);
            });
        model_events.extend(self.listened_model_events(&listens));
        if access != Access::Shared {
            return Invocations {
                listens,
                model_events,
                ..Invocations::default()
            };
        }
        let queue_entry = QUEUE_ENTRY_METHODS
            .iter()
            .any(|entry| return entry.eq_ignore_ascii_case(method));
        let command = (method.eq_ignore_ascii_case(COMMAND_ENTRY)
            && self.hierarchy.is(class, COMMAND))
        .then(|| return self.hooks.command(class).map(str::to_owned))
        .flatten();
        return Invocations {
            queued: queue_entry && self.bus_dispatched(class),
            listens,
            model_events,
            command,
        };
    }

    fn bus_dispatched(self, class: &str) -> bool {
        return self
            .codebase
            .class_implements(class.as_bytes(), SHOULD_QUEUE.as_bytes())
            || self.hierarchy.uses_trait(class, BUS_DISPATCHABLE);
    }
}

struct Declared {
    target: Target,
    class: String,
    access: Access,
}

pub(crate) struct Matcher<'c> {
    framework: Framework<'c>,
    hierarchy: Hierarchy<'c>,
    codebase: &'c CodebaseMetadata,
    forwards: &'c Forwards,
    members: BTreeMap<(Kind, String), Vec<Declared>>,
    globals: BTreeMap<(Kind, String), Target>,
    queued: BTreeMap<String, Vec<Creation>>,
    heard: Vec<Heard>,
    model_events: Vec<Fired>,
    commands: Vec<Run>,
}

impl<'c> Matcher<'c> {
    pub(crate) fn new(
        codebase: &'c CodebaseMetadata,
        forwards: &'c Forwards,
        hooks: &'c Hooks,
        listeners: &'c Listeners,
        request: &Request,
    ) -> Self {
        let framework = Framework::new(codebase, hooks, listeners);
        let mut matcher = Self {
            framework,
            hierarchy: Hierarchy(codebase),
            codebase,
            forwards,
            members: BTreeMap::new(),
            globals: BTreeMap::new(),
            queued: BTreeMap::new(),
            heard: Vec::new(),
            model_events: Vec::new(),
            commands: Vec::new(),
        };
        for target in &request.targets {
            let key = (target.kind, target.kind.member_key(&target.member));
            let Some(class) = &target.class else {
                matcher.globals.insert(key, target.clone());
                continue;
            };
            matcher.members.entry(key).or_default().push(Declared {
                target: target.clone(),
                class: class.clone(),
                access: matcher.hierarchy.access(target.kind, class, &target.member),
            });
            if target.kind != Kind::Method {
                continue;
            }
            let invocations = framework.invocations(class, &target.member);
            if invocations.queued {
                matcher
                    .queued
                    .entry(class.clone())
                    .or_default()
                    .push(Creation {
                        class: class.clone(),
                        method: target.member.clone(),
                    });
            }
            for event in invocations.model_events {
                matcher.model_events.push(Fired {
                    target: target.to_string(),
                    event,
                });
            }
            if let Some(name) = invocations.command {
                matcher.commands.push(Run {
                    target: target.to_string(),
                    class: class.clone(),
                    name,
                });
            }
            for (event, resolution) in invocations.listens {
                matcher.heard.push(Heard {
                    target: target.to_string(),
                    event,
                    resolution,
                });
            }
        }
        return matcher;
    }

    fn declaring(&self, kind: Kind, receiver: &str, member: &str) -> Option<String> {
        return match kind {
            Kind::Method => self
                .codebase
                .get_declaring_method_class(receiver.as_bytes(), member.as_bytes())
                .map(|class| return class.to_string()),
            Kind::Property => self
                .codebase
                .get_declaring_property_class(receiver.as_bytes(), format!("${member}").as_bytes())
                .map(|class| return class.to_string()),
            Kind::Constant => self.declaring_constant(receiver, member),
            Kind::Function | Kind::GlobalConstant => None,
        };
    }

    fn declaring_constant(&self, receiver: &str, member: &str) -> Option<String> {
        let name = word(member.as_bytes());
        let declares = |class: &str| {
            return self
                .codebase
                .get_class_like(class.as_bytes())
                .is_some_and(|metadata| {
                    return metadata.constants.contains_key(&name)
                        || metadata.enum_cases.contains_key(&name);
                });
        };
        let metadata = self.codebase.get_class_like(receiver.as_bytes())?;
        if !declares(receiver) {
            return None;
        }
        let topmost = metadata
            .all_parent_classes
            .iter()
            .map(|parent| return parent.to_string())
            .filter(|parent| return declares(parent))
            .max_by_key(|parent| {
                return self
                    .codebase
                    .get_class_like(parent.as_bytes())
                    .map_or(0, |ancestor| return ancestor.all_parent_classes.len());
            });
        return Some(topmost.unwrap_or_else(|| return metadata.original_name.to_string()));
    }

    fn receiver_reaches(&self, kind: Kind, receiver: &str, target: &str, member: &str) -> bool {
        if self.hierarchy.is_trait(target) {
            return self.hierarchy.uses_trait(receiver, target);
        }
        if self.hierarchy.is(target, receiver) {
            return true;
        }
        if !self.hierarchy.is(receiver, target) {
            return false;
        }
        return self
            .declaring(kind, receiver, member)
            .is_some_and(|declaring| {
                return self.hierarchy.is(target, &declaring)
                    || self.hierarchy.is_trait(&declaring)
                        && self.hierarchy.uses_trait(target, &declaring);
            });
    }

    fn forwarded(&self, receivers: &Classes) -> Vec<String> {
        let mut forwarded: Vec<String> = receivers
            .known()
            .iter()
            .filter_map(|class| return self.forwards.get(&lower(class)))
            .flatten()
            .cloned()
            .collect();
        forwarded.sort();
        forwarded.dedup();
        return forwarded;
    }

    fn with_forwards(&self, receivers: &Classes) -> Classes {
        let mut classes = receivers.known().to_vec();
        classes.extend(self.forwarded(receivers));
        classes.sort();
        classes.dedup();
        return receivers.with(classes);
    }

    fn nearest_constant(&self, receiver: &str, member: &str) -> Option<String> {
        let name = word(member.as_bytes());
        let declares = |metadata: &mago_codex::metadata::class_like::ClassLikeMetadata| {
            return metadata.constants.contains_key(&name)
                || metadata.enum_cases.contains_key(&name);
        };
        let mut current = self.codebase.get_class_like(receiver.as_bytes());
        let start = current;
        while let Some(metadata) = current {
            if declares(metadata) {
                return Some(metadata.original_name.to_string());
            }
            current = metadata
                .direct_parent_class
                .and_then(|parent| return self.codebase.get_class_like(parent.as_bytes()));
        }
        let mut interfaces: Vec<String> = start
            .into_iter()
            .flat_map(|metadata| return metadata.all_parent_interfaces.iter())
            .filter_map(|interface| return self.codebase.get_class_like(interface.as_bytes()))
            .filter(|interface| return declares(interface))
            .map(|interface| return interface.original_name.to_string())
            .collect();
        interfaces.sort();
        return interfaces.into_iter().next();
    }

    fn bound(&self, kind: Kind, receiver: &str, member: &str) -> Option<String> {
        return match kind {
            Kind::Method | Kind::Property => self.declaring(kind, receiver, member),
            Kind::Constant => self.nearest_constant(receiver, member),
            Kind::Function | Kind::GlobalConstant => None,
        };
    }

    fn reaches(
        &self,
        dispatch: Dispatch,
        kind: Kind,
        receiver: &str,
        class: &str,
        member: &str,
    ) -> bool {
        if !self.hierarchy.exists(class) || !self.hierarchy.exists(receiver) {
            return false;
        }
        return match dispatch {
            Dispatch::Late => self.receiver_reaches(kind, receiver, class, member),
            Dispatch::Exact => self.bound(kind, receiver, member).is_some_and(|bound| {
                return bound.eq_ignore_ascii_case(class)
                    || self.hierarchy.is_trait(&bound)
                        && self
                            .trait_copy(receiver, &bound)
                            .is_some_and(|copy| return copy.eq_ignore_ascii_case(class));
            }),
        };
    }

    fn trait_copy(&self, receiver: &str, used: &str) -> Option<String> {
        let used = ascii_lowercase_word(used.as_bytes());
        let mut current = self.codebase.get_class_like(receiver.as_bytes());
        while let Some(metadata) = current {
            if metadata.used_traits.contains(&used) {
                return Some(metadata.original_name.to_string());
            }
            current = metadata
                .direct_parent_class
                .and_then(|parent| return self.codebase.get_class_like(parent.as_bytes()));
        }
        return None;
    }

    fn member_use(
        &self,
        kind: Kind,
        member: &str,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Option<&str>,
    ) -> Vec<Match> {
        let candidates = self
            .members
            .get(&(kind, kind.member_key(member)))
            .into_iter()
            .flatten();
        return candidates
            .filter(|declared| return self.hierarchy.sees(scope, &declared.access))
            .filter_map(|declared| {
                let resolution = receivers.matching(|receiver| {
                    return self.reaches(dispatch, kind, receiver, &declared.class, member);
                })?;
                return Some(Match {
                    target: declared.target.to_string(),
                    resolution,
                });
            })
            .collect();
    }

    fn any_use(
        &self,
        kind: Kind,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Option<&str>,
    ) -> Vec<Match> {
        let receivers = if kind == Kind::Method {
            self.with_forwards(receivers)
        } else {
            receivers.clone()
        };
        return self
            .members
            .iter()
            .filter(|((declared_kind, _), _)| return *declared_kind == kind)
            .flat_map(|(_, declared)| return declared.iter())
            .filter(|declared| return self.hierarchy.sees(scope, &declared.access))
            .filter_map(|declared| {
                receivers.matching(|receiver| {
                    return self.reaches(
                        dispatch,
                        kind,
                        receiver,
                        &declared.class,
                        &declared.target.member,
                    );
                })?;
                return Some(Match {
                    target: declared.target.to_string(),
                    resolution: Resolution::ByName,
                });
            })
            .collect();
    }

    fn magic_use(
        &self,
        magic: Magic,
        member: Option<&str>,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Option<&str>,
    ) -> Vec<Match> {
        let method = magic.method();
        let candidates = self
            .members
            .get(&(Kind::Method, Kind::Method.member_key(method)))
            .into_iter()
            .flatten();
        return candidates
            .filter(|declared| return self.hierarchy.sees(scope, &declared.access))
            .filter_map(|declared| {
                let reached = receivers.matching(|receiver| {
                    let runtime = if self.hierarchy.is(&declared.class, receiver) {
                        declared.class.as_str()
                    } else {
                        receiver
                    };
                    return self.reaches(dispatch, Kind::Method, receiver, &declared.class, method)
                        && member.is_none_or(|member| {
                            return !serves(self.hierarchy, magic, runtime, member, scope);
                        });
                })?;
                return Some(Match {
                    target: declared.target.to_string(),
                    resolution: if member.is_some() {
                        reached
                    } else {
                        Resolution::ByName
                    },
                });
            })
            .collect();
    }

    fn global_use(&self, kind: Kind, candidates: &[String]) -> Vec<Match> {
        return candidates
            .iter()
            .find_map(|candidate| return self.globals.get(&(kind, kind.member_key(candidate))))
            .map_or_else(Vec::new, |target| {
                return vec![Match {
                    target: target.to_string(),
                    resolution: Resolution::Typed,
                }];
            });
    }

    fn any_is(&self, classes: &Classes, class: &str) -> Option<Resolution> {
        let target_is_trait = self.hierarchy.is_trait(class);
        return classes.matching(|candidate| {
            return self.hierarchy.exists(class)
                && self.hierarchy.exists(candidate)
                && if target_is_trait {
                    self.hierarchy.uses_trait(candidate, class)
                } else {
                    self.hierarchy.is(candidate, class)
                };
        });
    }

    fn model_event_use(
        &self,
        method: &str,
        instance_of: &Classes,
        query_of: &Classes,
    ) -> Vec<Match> {
        let fires = |names: &[String]| {
            return names
                .iter()
                .any(|name| return name.eq_ignore_ascii_case(method));
        };
        return self
            .model_events
            .iter()
            .filter_map(|entry| {
                let on = [
                    (&entry.event.instance, instance_of),
                    (&entry.event.query, query_of),
                ]
                .into_iter()
                .filter(|(names, _)| return fires(names))
                .filter_map(|(_, classes)| return self.any_is(classes, &entry.event.model))
                .min()?;
                return Some(Match {
                    target: entry.target.clone(),
                    resolution: on.max(entry.event.resolution),
                });
            })
            .collect();
    }

    fn command_use(&self, method: &str, receivers: &Classes, names: &[String]) -> Vec<Match> {
        let Some(resolution) = COMMAND_CALLERS
            .iter()
            .filter(|(_, methods)| {
                return methods
                    .iter()
                    .any(|name| return name.eq_ignore_ascii_case(method));
            })
            .filter_map(|(caller, _)| return self.any_is(receivers, caller))
            .min()
        else {
            return Vec::new();
        };
        return self
            .commands
            .iter()
            .filter(|entry| {
                return names.iter().any(|name| {
                    return name.eq_ignore_ascii_case(&entry.class) || *name == entry.name;
                });
            })
            .map(|entry| {
                return Match {
                    target: entry.target.clone(),
                    resolution,
                };
            })
            .collect();
    }

    fn creates_with(&self, class: &str, method: &str) -> bool {
        let method = ascii_lowercase_word(method.as_bytes());
        return [BUS_DISPATCHABLE, EVENT_DISPATCHABLE].iter().any(|used| {
            return self.hierarchy.uses_trait(class, used)
                && self
                    .codebase
                    .get_class_like(used.as_bytes())
                    .is_some_and(|metadata| return metadata.methods.contains(&method));
        });
    }

    fn creation_use(&self, classes: &[String]) -> Vec<Match> {
        let mut found = Vec::new();
        for created in classes
            .iter()
            .filter(|class| return self.hierarchy.exists(class))
        {
            for (entry_class, creations) in &self.queued {
                if !self.hierarchy.is(created, entry_class) {
                    continue;
                }
                let taken = creations.iter().filter(|creation| {
                    return self
                        .declaring(Kind::Method, created, &creation.method)
                        .is_some_and(|declaring| {
                            return declaring.eq_ignore_ascii_case(&creation.class);
                        });
                });
                found.extend(taken.map(|creation| {
                    return Match {
                        target: format!("method {}::{}", creation.class, creation.method),
                        resolution: Resolution::Typed,
                    };
                }));
            }
            found.extend(
                self.heard
                    .iter()
                    .filter(|heard| {
                        return matches!(heard.event, Event::Class(_) | Event::Pattern(_))
                            && self.framework.hears(&heard.event, created);
                    })
                    .map(|heard| {
                        return Match {
                            target: heard.target.clone(),
                            resolution: heard.resolution,
                        };
                    }),
            );
        }
        return found;
    }

    fn dispatch_use(&self, names: &[String], resolution: Resolution) -> Vec<Match> {
        return self
            .heard
            .iter()
            .filter_map(|heard| {
                if heard.event == Event::Any {
                    return Some(Match {
                        target: heard.target.clone(),
                        resolution: Resolution::ByName,
                    });
                }
                return names
                    .iter()
                    .any(|name| return self.framework.hears(&heard.event, name))
                    .then(|| {
                        return Match {
                            target: heard.target.clone(),
                            resolution: resolution.max(heard.resolution),
                        };
                    });
            })
            .collect();
    }

    fn dispatching(&self, member: &str, receivers: &Classes, through: &str) -> Option<Resolution> {
        if !DISPATCHES
            .iter()
            .any(|name| return name.eq_ignore_ascii_case(member))
        {
            return None;
        }
        return self.any_is(receivers, through);
    }

    pub(crate) fn matches(&self, reference: &Reference, scope: Option<&str>) -> Vec<Match> {
        return match reference {
            Reference::Function { candidates, names } => {
                let mut found = self.global_use(Kind::Function, candidates);
                if candidates
                    .iter()
                    .any(|candidate| return candidate.eq_ignore_ascii_case(EVENT_HELPER))
                {
                    found.extend(self.dispatch_use(names, Resolution::Typed));
                }
                found
            }
            Reference::Constant { candidates } => self.global_use(Kind::GlobalConstant, candidates),
            Reference::Method {
                member,
                receivers,
                query,
                names,
            } => {
                let mut found = self.member_use(
                    Kind::Method,
                    member,
                    &self.with_forwards(receivers),
                    Dispatch::Late,
                    scope,
                );
                found.extend(self.model_event_use(member, receivers, query));
                found.extend(self.command_use(member, receivers, names));
                if let Some(resolution) = self.dispatching(member, receivers, DISPATCHER) {
                    found.extend(self.dispatch_use(names, resolution));
                }
                found
            }
            Reference::Static {
                member,
                receivers,
                dispatch,
                names,
            } => {
                let mut found = self.member_use(Kind::Method, member, receivers, *dispatch, scope);
                found.extend(self.member_use(
                    Kind::Method,
                    member,
                    &Classes::Known(self.forwarded(receivers)),
                    Dispatch::Late,
                    scope,
                ));
                let created: Vec<String> = receivers
                    .known()
                    .iter()
                    .filter(|class| return self.creates_with(class, member))
                    .cloned()
                    .collect();
                found.extend(self.creation_use(&created));
                if !created.is_empty() {
                    found.extend(self.dispatch_use(&created, Resolution::Typed));
                }
                found.extend(self.model_event_use(member, &Classes::Known(Vec::new()), receivers));
                found.extend(self.command_use(member, receivers, names));
                if let Some(resolution) = self.dispatching(member, receivers, EVENT_FACADE) {
                    found.extend(self.dispatch_use(names, resolution));
                }
                found
            }
            Reference::New { classes, dispatch } => {
                let mut found =
                    self.member_use(Kind::Method, CONSTRUCTOR, classes, *dispatch, scope);
                found.extend(self.creation_use(classes.known()));
                found
            }
            Reference::ClassConstant {
                member,
                classes,
                dispatch,
            } => self.member_use(Kind::Constant, member, classes, *dispatch, scope),
            Reference::Property {
                member,
                receivers,
                dispatch,
            } => self.member_use(Kind::Property, member, receivers, *dispatch, scope),
            Reference::Any {
                kind,
                receivers,
                dispatch,
            } => self.any_use(*kind, receivers, *dispatch, scope),
            Reference::Magic {
                magic,
                member,
                receivers,
                dispatch,
            } => self.magic_use(*magic, member.as_deref(), receivers, *dispatch, scope),
        };
    }

    pub(crate) fn implied(&self) -> bool {
        return IMPLIED.iter().any(|method| {
            return self
                .members
                .contains_key(&(Kind::Method, Kind::Method.member_key(method)));
        });
    }

    pub(crate) const fn names_members(&self) -> bool {
        return !self.members.is_empty();
    }

    pub(crate) fn needles(&self) -> BTreeSet<String> {
        let constructs = self
            .members
            .contains_key(&(Kind::Method, CONSTRUCTOR.to_owned()));
        let creates =
            (constructs || !self.queued.is_empty() || !self.heard.is_empty()).then_some(NEW);
        let mut needles: BTreeSet<String> = self
            .members
            .keys()
            .chain(self.globals.keys())
            .map(|(_, member)| return short_name(member))
            .chain(creates)
            .map(str::to_ascii_lowercase)
            .collect();
        if !self.heard.is_empty() {
            needles.extend(
                DISPATCHES
                    .iter()
                    .chain(std::iter::once(&EVENT_HELPER))
                    .map(|name| return name.to_ascii_lowercase()),
            );
        }
        if !self.queued.is_empty() || !self.heard.is_empty() {
            for used in [BUS_DISPATCHABLE, EVENT_DISPATCHABLE] {
                let methods = self
                    .codebase
                    .get_class_like(used.as_bytes())
                    .into_iter()
                    .flat_map(|metadata| return metadata.methods.iter());
                needles
                    .extend(methods.map(|method| return method.to_string().to_ascii_lowercase()));
            }
        }
        for entry in &self.model_events {
            needles.extend(
                entry
                    .event
                    .instance
                    .iter()
                    .chain(entry.event.query.iter())
                    .map(|method| return method.to_ascii_lowercase()),
            );
        }
        if !self.commands.is_empty() {
            needles.extend(
                COMMAND_CALLERS
                    .iter()
                    .flat_map(|(_, methods)| return methods.iter())
                    .map(|method| return method.to_ascii_lowercase()),
            );
        }
        needles.remove("");
        return needles;
    }

    pub(crate) fn attributed(&self, target: String, using: Option<&str>) -> String {
        let Some(using) = using else {
            return target;
        };
        let class = target
            .split_once(' ')
            .and_then(|(_, member)| return member.split_once("::"))
            .map(|(class, _)| return class.to_owned());
        return match class {
            Some(class) if self.hierarchy.is(using, &class) => format!("{target}{VIA}{using}"),
            _ => target,
        };
    }
}
