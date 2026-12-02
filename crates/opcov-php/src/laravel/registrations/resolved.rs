use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::visibility::Visibility;
use mago_word::ascii_lowercase_word;

use super::configuration::{Base, Configuration, entries, field};
use super::families::{AUTH, Family, Instances, Keyed, LOG};
use super::{
    Callable, Collected, DefaultDriver, Extension, Handled, Handling, Name, Origin, Receiver,
    Registers, Runs, Through,
};
use crate::binding::{Binding, Closed};
use crate::consumers::Untyped;
use crate::hierarchy::Hierarchy;
use crate::index::Source;
use crate::laravel::Forwards;
use crate::laravel::bindings::{Condition, Table};
use crate::laravel::container::FACADE;
use crate::laravel::providers::RegisteredProviders;
use crate::laravel::values::{Key, Possible, Value, of_type};
use crate::members::Lines;
use crate::target::Resolution;
use crate::types::{Classes, Reading, classes_of};

const MACROS_PROPERTY: &[u8] = b"$macros";
const MACRO_METHOD: &str = "macro";
const CARBON_MACRO: &str = "Carbon\\Traits\\Macro";
const EXTEND_METHOD: &str = "extend";
const REBINDS_CALLBACKS: &str = "Illuminate\\Support\\RebindsCallbacksToSelf";
const EXCEPTIONS: &str = "Illuminate\\Foundation\\Configuration\\Exceptions";
const HANDLER: &str = "Illuminate\\Foundation\\Exceptions\\Handler";
const DEFERRABLE: &[u8] = b"Illuminate\\Contracts\\Support\\DeferrableProvider";
const PROVIDES: &str = "provides";
const WHEN: &str = "when";
const DRIVER_KEY: &[u8] = b"$driverKey";
const DRIVER: &str = "driver";
const HANDLE: &str = "handle";
const INVOKE: &str = "__invoke";
const CUSTOM_DRIVER: &str = "custom";
const TAP_ARGUMENTS: char = ':';
const OCTANE_LISTENERS: &str = "octane.listeners";
const USER_PROVIDERS: &str = "auth.providers";
const GUARD_PROVIDER: &str = "provider";
const DEFAULT_PROVIDER: &str = "auth.defaults.provider";

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Phase {
    Register,
    Boot,
}

impl Phase {
    pub(crate) const fn method(self) -> &'static str {
        return match self {
            Self::Register => "register",
            Self::Boot => "boot",
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Certainty {
    Always,
    Conditional,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Loading {
    Eager,
    Deferred {
        services: Option<Vec<String>>,
        events: Vec<String>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Stores {
    Known(Vec<String>),
    Any,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Chosen {
    Named(Vec<(String, Resolution)>),
    Every(Resolution),
    Any,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Selection {
    pub(crate) family: &'static Family,
    pub(crate) managers: Vec<String>,
    pub(crate) chosen: Chosen,
    pub(crate) default: Option<Resolution>,
    pub(crate) fixed: Vec<(&'static str, Resolution)>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Reach {
    Provider {
        provider: String,
        phase: Phase,
        certainty: Certainty,
        loading: Loading,
    },
    Macro {
        stores: Stores,
        name: Option<String>,
    },
    Mixed {
        holder: String,
        mixin: String,
    },
    Driver {
        extension: Extension,
        driver: Option<String>,
        selection: Selection,
    },
    Configured {
        key: String,
        selection: Selection,
    },
    Listens {
        key: String,
        event: String,
    },
    Exception {
        handling: Handling,
        handled: Option<Vec<String>>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Reached {
    pub(crate) reach: Reach,
    pub(crate) resolution: Resolution,
    pub(crate) callable: Option<Callable>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Containers(Option<Arc<Table>>);

impl Containers {
    pub(in crate::laravel) const fn of(table: Arc<Table>) -> Self {
        return Self(Some(table));
    }

    fn classes(&self, codebase: &CodebaseMetadata, name: &str) -> Option<Vec<String>> {
        return self.0.as_ref()?.classes(codebase, name);
    }
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Registrations {
    members: BTreeMap<(String, String), Vec<Reached>>,
    scripts: BTreeMap<String, Vec<Reached>>,
    functions: BTreeMap<String, Vec<Reached>>,
    bound: BTreeMap<String, Vec<(Closed, Binding)>>,
    mixed: BTreeMap<(String, String), Binding>,
    forwards: Forwards,
    base: Base,
    configuration: Configuration,
    untyped: Vec<Untyped>,
}

pub(crate) struct Inputs<'i> {
    pub(crate) codebase: &'i CodebaseMetadata,
    pub(crate) forwards: &'i Forwards,
    pub(crate) containers: Containers,
    pub(crate) base: Base,
    pub(crate) registered: &'i RegisteredProviders,
    pub(crate) sources: &'i [Source],
}

fn key(class: &str, method: &str) -> (String, String) {
    return (
        class.trim_start_matches('\\').to_ascii_lowercase(),
        method.to_ascii_lowercase(),
    );
}

fn texts(possible: &Possible) -> (Vec<String>, bool) {
    let mut found = Vec::new();
    let mut unknown = false;
    for value in possible.iter() {
        match value {
            Value::Text(text) => found.push(text.clone()),
            Value::Unknown => unknown = true,
            _ => {}
        }
    }
    return (found, unknown);
}

fn listed(possible: &Possible) -> (Vec<String>, bool) {
    let mut found = Vec::new();
    let mut unknown = false;
    for value in possible.iter() {
        match value {
            Value::Array(items) => {
                for (_, item) in items {
                    let (texts, open) = texts(item);
                    found.extend(texts);
                    unknown |= open;
                }
            }
            Value::Text(text) => found.push(text.clone()),
            Value::Unknown => unknown = true,
            _ => {}
        }
    }
    return (found, unknown);
}

fn certain(possible: &Possible) -> Resolution {
    return if possible.iter().count() == 1 {
        Resolution::Typed
    } else {
        Resolution::ByName
    };
}

pub(crate) fn store(hierarchy: Hierarchy<'_>, class: &str) -> Option<String> {
    let codebase = hierarchy.codebase();
    if hierarchy.exists(CARBON_MACRO) && hierarchy.uses_trait(class, CARBON_MACRO) {
        return Some(CARBON_MACRO.to_owned());
    }
    let declaring = codebase.get_declaring_property_class(class.as_bytes(), MACROS_PROPERTY)?;
    if !hierarchy.is_trait(&declaring.to_string()) {
        return codebase
            .get_class_like(declaring.as_bytes())
            .map(|metadata| return metadata.original_name.to_string());
    }
    let used = ascii_lowercase_word(declaring.as_bytes());
    let mut current = codebase.get_class_like(class.as_bytes());
    while let Some(metadata) = current {
        if metadata.used_traits.contains(&used) {
            return Some(metadata.original_name.to_string());
        }
        current = metadata
            .direct_parent_class
            .and_then(|parent| return codebase.get_class_like(parent.as_bytes()));
    }
    return None;
}

pub(crate) fn mixed_in(hierarchy: Hierarchy<'_>, class: &str) -> Vec<String> {
    let codebase = hierarchy.codebase();
    let Some(metadata) = codebase.get_class_like(class.as_bytes()) else {
        return Vec::new();
    };
    return std::iter::once(metadata)
        .chain(
            metadata
                .all_parent_classes
                .iter()
                .filter_map(|parent| return codebase.get_class_like(parent.as_bytes())),
        )
        .flat_map(|ancestor| return ancestor.mixins.iter())
        .flat_map(|mixin| {
            return classes_of(&mixin.type_union, Some(class), Reading::Objects)
                .known()
                .to_vec();
        })
        .collect();
}

struct Resolving<'r> {
    hierarchy: Hierarchy<'r>,
    sources: &'r [Source],
    lines: BTreeMap<String, Lines>,
    forwards: &'r Forwards,
    containers: &'r Containers,
    configuration: Configuration,
    collected: Collected,
    members: BTreeMap<(String, String), Vec<Reached>>,
    scripts: BTreeMap<String, Vec<Reached>>,
    functions: BTreeMap<String, Vec<Reached>>,
    bound: BTreeMap<String, Vec<(Closed, Binding)>>,
    mixed: BTreeMap<(String, String), Binding>,
    untyped: Vec<Untyped>,
}

impl Resolving<'_> {
    const fn codebase(&self) -> &CodebaseMetadata {
        return self.hierarchy.codebase();
    }

    fn original(&self, class: &str) -> String {
        return self
            .codebase()
            .get_class_like(class.as_bytes())
            .map_or_else(
                || return class.trim_start_matches('\\').to_owned(),
                |metadata| {
                    return metadata.original_name.to_string();
                },
            );
    }

    fn declaring(&self, class: &str, method: &str) -> (String, String) {
        let declaring = self
            .codebase()
            .get_declaring_method_class(class.as_bytes(), method.as_bytes())
            .map_or_else(
                || return class.to_owned(),
                |declaring| return declaring.to_string(),
            );
        return key(&declaring, method);
    }

    fn reach_member(&mut self, class: &str, method: &str, reached: Reached) {
        let at = self.declaring(class, method);
        let list = self.members.entry(at).or_default();
        if !list.contains(&reached) {
            list.push(reached);
        }
    }

    fn lines(&mut self, path: &str) -> Option<&Lines> {
        if !self.lines.contains_key(path) {
            let source = self
                .sources
                .iter()
                .find(|source| return source.path == path)?;
            self.lines
                .insert(path.to_owned(), Lines::of(source.file.contents.as_ref()));
        }
        return self.lines.get(path);
    }

    fn reach(&mut self, path: &str, origin: &Origin, runs: &Runs, mut reached: Reached) {
        let list = match (runs, origin) {
            (Runs::Method { class, method }, _) => {
                self.reach_member(class, method, reached);
                return;
            }
            (Runs::Unknown, _) => return,
            (Runs::Closure(closed), origin) => {
                let (first, last) = closed.offsets();
                reached.callable = self
                    .lines(path)
                    .map(|lines| return Callable::new(lines.line(first), lines.line(last)));
                match origin {
                    Origin::Member(owner) => self
                        .members
                        .entry(key(&owner.class, &owner.method))
                        .or_default(),
                    Origin::Function(function) => self
                        .functions
                        .entry(function.trim_start_matches('\\').to_ascii_lowercase())
                        .or_default(),
                    Origin::Script => self.scripts.entry(path.to_owned()).or_default(),
                }
            }
        };
        if !list.contains(&reached) {
            list.push(reached);
        }
    }

    fn classes(&self, receiver: &Receiver) -> Option<Vec<String>> {
        let hierarchy = self.hierarchy;
        return match receiver {
            Receiver::Class(class) => {
                let facade = hierarchy.exists(class)
                    && self.codebase().is_instance_of(class.as_bytes(), FACADE);
                match self.forwards.get(&class.to_ascii_lowercase()) {
                    Some(targets) if facade => Some(targets.clone()),
                    _ if facade => None,
                    _ => Some(vec![self.original(class)]),
                }
            }
            Receiver::Property { class, property } => {
                let property = self
                    .codebase()
                    .get_declaring_property(class.as_bytes(), format!("${property}").as_bytes())?;
                let union = property
                    .type_metadata
                    .as_ref()
                    .or(property.type_declaration_metadata.as_ref())?;
                let classes = classes_of(&union.type_union, Some(class), Reading::Objects);
                (!classes.is_open() && !classes.known().is_empty())
                    .then(|| return classes.known().to_vec())
            }
            Receiver::Container(name) => {
                self.containers.classes(self.codebase(), name).or_else(|| {
                    return hierarchy
                        .exists(name)
                        .then(|| return vec![self.original(name)]);
                })
            }
            Receiver::Unknown => None,
        };
    }

    fn unattributed(&mut self, path: &str, origin: &Origin, what: &str) {
        let place = match origin {
            Origin::Member(owner) => format!("{}::{}", owner.class, owner.method),
            Origin::Function(function) => format!("{function}()"),
            Origin::Script => String::from("the file's top level"),
        };
        self.untyped.push(Untyped {
            path: path.to_owned(),
            error: format!(
                "{place} registers {what} on a receiver opcov cannot type, so the code it registers has no consumers"
            ),
        });
    }

    fn names(&self, name: &Name) -> Option<Vec<(String, Resolution)>> {
        return match name {
            Name::Literal(literal) => Some(vec![(literal.clone(), Resolution::Typed)]),
            Name::Config(key) => {
                let value = self.configuration.get(key);
                let (found, unknown) = texts(&value);
                if unknown {
                    return None;
                }
                let resolution = certain(&value);
                Some(
                    found
                        .into_iter()
                        .map(|name| return (name, resolution))
                        .collect(),
                )
            }
            Name::Unknown => None,
        };
    }

    fn matching(possible: &Possible, names: &[(String, Resolution)]) -> Option<Resolution> {
        let (found, unknown) = texts(possible);
        let exact = names
            .iter()
            .filter(|(name, _)| return found.contains(name))
            .map(|(_, resolution)| return (*resolution).max(certain(possible)))
            .min();
        return exact.or_else(|| return unknown.then_some(Resolution::ByName));
    }

    fn declared_default(&self, manager: &str, fallback: Option<&str>) -> Option<Possible> {
        let collected = self
            .collected
            .defaults
            .iter()
            .find(|(class, _)| return self.hierarchy.is(manager, class))
            .map(|(_, default)| return default);
        return match (collected, fallback) {
            (Some(DefaultDriver::Literal(literal)), _) => Some(Possible::text(literal)),
            (Some(DefaultDriver::Config(key)), _) => Some(self.configuration.get(key)),
            (None, Some(key)) => Some(self.configuration.get(key)),
            (None, None) => None,
        };
    }

    fn default(&self, family: &Family, manager: &str, chosen: &Chosen) -> Option<Resolution> {
        let configured = match family.instances {
            Instances::Configured { default, .. } => Some(self.configuration.get(default)),
            Instances::Drivers { default } => self.declared_default(manager, default),
            Instances::Declared => self.declared_default(manager, None),
            Instances::Client { .. } => None,
        };
        return match chosen {
            Chosen::Every(resolution) => Some(*resolution),
            Chosen::Any => Some(Resolution::ByName),
            Chosen::Named(named) => configured.map_or(Some(Resolution::ByName), |configured| {
                return Self::matching(&configured, named);
            }),
        };
    }

    fn fixed(&self, family: &Family, chosen: &Chosen) -> Vec<(&'static str, Resolution)> {
        return family
            .fixed
            .iter()
            .filter_map(|fixed| {
                let mut configured = self.configuration.get(fixed.key);
                if configured.contains(&Value::Null) {
                    configured.join(Possible::text(fixed.fallback));
                }
                let resolution = match chosen {
                    Chosen::Every(resolution) => Some(*resolution),
                    Chosen::Any => Some(Resolution::ByName),
                    Chosen::Named(named) => Self::matching(&configured, named),
                }?;
                return Some((fixed.member, resolution));
            })
            .collect();
    }

    fn configured(
        &self,
        collection: &str,
        driver: &str,
        keyed: Keyed,
        names: &[(String, Resolution)],
    ) -> Chosen {
        return Chosen::Named(
            entries(&self.configuration.get(collection))
                .into_iter()
                .filter_map(|(instance, value)| {
                    let Key::Text(instance) = instance else {
                        return None;
                    };
                    let by_name = names
                        .iter()
                        .filter(|(name, _)| return *name == instance)
                        .map(|(_, resolution)| return *resolution)
                        .min();
                    let resolution = match (keyed, by_name) {
                        (Keyed::NameOrDriver, Some(resolution)) => Some(resolution),
                        (Keyed::Driver | Keyed::NameOrDriver, _) => {
                            Self::matching(&field(&value, driver), names)
                        }
                    }?;
                    return Some((instance, resolution));
                })
                .collect(),
        );
    }

    fn driver_key(&self, manager: &str) -> String {
        return self
            .codebase()
            .get_declaring_property(manager.as_bytes(), DRIVER_KEY)
            .and_then(|property| return property.default_type_metadata.as_ref())
            .and_then(|default| {
                return texts(&of_type(&default.type_union)).0.into_iter().next();
            })
            .unwrap_or_else(|| return DRIVER.to_owned());
    }

    fn instances(
        &self,
        family: &Family,
        manager: &str,
        names: Option<&[(String, Resolution)]>,
    ) -> Chosen {
        let Some(names) = names else {
            return Chosen::Any;
        };
        return match family.instances {
            Instances::Drivers { .. } => Chosen::Named(names.to_vec()),
            Instances::Configured {
                collection,
                driver,
                keyed,
                ..
            } => self.configured(collection, driver, keyed, names),
            Instances::Client { key, fallback } => {
                let mut client = self.configuration.get(key);
                if client.contains(&Value::Null) {
                    client.join(Possible::text(fallback));
                }
                Self::matching(&client, names).map_or(Chosen::Named(Vec::new()), Chosen::Every)
            }
            Instances::Declared => self
                .collected
                .instances
                .iter()
                .find(|(class, _)| return self.hierarchy.is(manager, class))
                .map_or(Chosen::Any, |(_, prefix)| {
                    return self.configured(
                        prefix,
                        &self.driver_key(manager),
                        Keyed::Driver,
                        names,
                    );
                }),
        };
    }

    fn guards_providing(&self, names: Option<&[(String, Resolution)]>) -> Chosen {
        let Some(names) = names else {
            return Chosen::Any;
        };
        let providers: Vec<(String, Resolution)> = entries(&self.configuration.get(USER_PROVIDERS))
            .into_iter()
            .filter_map(|(provider, value)| {
                let Key::Text(provider) = provider else {
                    return None;
                };
                return Self::matching(&field(&value, "driver"), names)
                    .map(|resolution| return (provider, resolution));
            })
            .collect();
        let Instances::Configured { collection, .. } = AUTH.instances else {
            return Chosen::Named(Vec::new());
        };
        let fallback = self.configuration.get(DEFAULT_PROVIDER);
        return Chosen::Named(
            entries(&self.configuration.get(collection))
                .into_iter()
                .filter_map(|(guard, value)| {
                    let Key::Text(guard) = guard else {
                        return None;
                    };
                    let mut provider = field(&value, GUARD_PROVIDER);
                    if provider.contains(&Value::Null) {
                        provider.join(fallback.clone());
                    }
                    return Self::matching(&provider, &providers)
                        .map(|resolution| return (guard, resolution));
                })
                .collect(),
        );
    }

    fn extension(
        &mut self,
        path: &str,
        origin: &Origin,
        receiver: &Receiver,
        extension: Extension,
        name: &Name,
        runs: &Runs,
    ) {
        let Some(classes) = self.classes(receiver) else {
            self.unattributed(path, origin, "a driver");
            return;
        };
        let names = self.names(name);
        for manager in classes {
            let Some(family) = Family::of(self.hierarchy, &manager) else {
                continue;
            };
            let chosen = match extension {
                Extension::UserProvider if family == &AUTH => {
                    self.guards_providing(names.as_deref())
                }
                Extension::UserProvider | Extension::RequestGuard if family != &AUTH => continue,
                Extension::Driver
                | Extension::Connector
                | Extension::RequestGuard
                | Extension::UserProvider => self.instances(family, &manager, names.as_deref()),
            };
            let default = self.default(family, &manager, &chosen);
            let fixed = self.fixed(family, &chosen);
            let driver = match name {
                Name::Literal(literal) => Some(literal.clone()),
                Name::Config(_) | Name::Unknown => None,
            };
            let resolution = if names.is_some() {
                Resolution::Typed
            } else {
                Resolution::ByName
            };
            self.reach(
                path,
                origin,
                runs,
                Reached {
                    reach: Reach::Driver {
                        extension,
                        driver,
                        selection: Selection {
                            family,
                            managers: vec![manager.clone()],
                            chosen,
                            default,
                            fixed,
                        },
                    },
                    resolution,
                    callable: None,
                },
            );
        }
    }

    fn stores(&self, receiver: &Receiver) -> Stores {
        let Some(classes) = self.classes(receiver) else {
            return Stores::Any;
        };
        let mut stores: Vec<String> = classes
            .iter()
            .filter_map(|class| return store(self.hierarchy, class))
            .collect();
        if stores.len() != classes.len() || stores.is_empty() {
            return Stores::Any;
        }
        stores.sort();
        stores.dedup();
        return Stores::Known(stores);
    }

    fn bind(&mut self, path: &str, closed: Closed, binding: Binding) {
        self.bound
            .entry(path.to_owned())
            .or_default()
            .push((closed, binding));
    }

    fn macro_binding(&self, receiver: &Receiver, through: Through) -> Option<Binding> {
        let Some(classes) = self.classes(receiver) else {
            return Some(Binding::Unknown);
        };
        let global = classes
            .iter()
            .filter(|class| {
                return through == Through::Class
                    || self
                        .codebase()
                        .get_declaring_method_class(class.as_bytes(), MACRO_METHOD.as_bytes())
                        .is_some();
            })
            .count();
        return match global {
            0 => None,
            all if all == classes.len() => Some(Binding::to_one(&classes)),
            _ => Some(Binding::Unknown),
        };
    }

    fn driver_binding(&self, receiver: &Receiver) -> Option<Binding> {
        let Some(classes) = self.classes(receiver) else {
            return Some(Binding::Unknown);
        };
        let rebinding = classes
            .iter()
            .filter(|class| {
                return self
                    .codebase()
                    .get_declaring_method_class(class.as_bytes(), EXTEND_METHOD.as_bytes())
                    .is_some_and(|declaring| {
                        return self.hierarchy.exists(REBINDS_CALLBACKS)
                            && self
                                .hierarchy
                                .uses_trait(&declaring.to_string(), REBINDS_CALLBACKS);
                    });
            })
            .count();
        return match rebinding {
            0 => None,
            all if all == classes.len() => Some(Binding::to_one(&classes)),
            _ => Some(Binding::Unknown),
        };
    }

    fn registers_statically(&self, receiver: &Receiver) -> bool {
        return self.classes(receiver).is_some_and(|classes| {
            return classes.iter().all(|class| {
                return self
                    .codebase()
                    .get_declaring_method_class(class.as_bytes(), MACRO_METHOD.as_bytes())
                    .is_some();
            });
        });
    }

    fn mixin(&mut self, receiver: &Receiver, mixin: &str, global: bool) {
        let stores = self.stores(receiver);
        let resolution = match (&stores, global) {
            (Stores::Known(_), true) => Resolution::Typed,
            _ => Resolution::ByName,
        };
        let Some(metadata) = self.codebase().get_class_like(mixin.as_bytes()) else {
            return;
        };
        let mixin = metadata.original_name.to_string();
        let mut methods: Vec<(String, String)> = metadata
            .declaring_method_ids
            .values()
            .filter_map(|id| {
                let class = id.get_class_name().to_string();
                let method = self.codebase().get_method_by_id(id)?;
                let private = method
                    .method_metadata
                    .as_ref()
                    .is_some_and(|metadata| return metadata.visibility == Visibility::Private);
                if private {
                    return None;
                }
                return Some((class, method.original_name.to_string()));
            })
            .collect();
        methods.sort();
        let holder = receiver.class().map(str::to_owned);
        let binding = self
            .classes(receiver)
            .map_or(Binding::Unknown, |classes| return Binding::to_one(&classes));
        for (class, method) in methods {
            let bound = self.mixed.remove(&key(&class, &method)).map_or_else(
                || return binding.clone(),
                |seen| return seen.merge(&binding),
            );
            self.mixed.insert(key(&class, &method), bound);
            self.reach_member(
                &class,
                &method,
                Reached {
                    reach: Reach::Macro {
                        stores: stores.clone(),
                        name: Some(method.clone()),
                    },
                    resolution,
                    callable: None,
                },
            );
            if let Some(holder) = &holder {
                self.reach_member(
                    &class,
                    &method,
                    Reached {
                        reach: Reach::Mixed {
                            holder: holder.clone(),
                            mixin: mixin.clone(),
                        },
                        resolution: Resolution::Typed,
                        callable: None,
                    },
                );
            }
        }
    }

    fn handled(&self, runs: &Runs, handled: &Handled) -> (Option<Vec<String>>, Resolution) {
        return match (handled, runs) {
            (Handled::Any, _) => (None, Resolution::Typed),
            (Handled::Declared(classes), _) => (Some(classes.clone()), Resolution::Typed),
            (Handled::Untyped, Runs::Method { class, method }) => {
                let first = self
                    .codebase()
                    .get_method(class.as_bytes(), method.as_bytes())
                    .and_then(|method| return method.parameters.first())
                    .and_then(|parameter| {
                        return parameter
                            .type_declaration_metadata
                            .as_ref()
                            .or(parameter.type_metadata.as_ref());
                    })
                    .map(|union| {
                        return classes_of(&union.type_union, Some(class), Reading::Objects);
                    });
                match first {
                    Some(Classes::Known(classes)) if !classes.is_empty() => {
                        (Some(classes), Resolution::Typed)
                    }
                    _ => (None, Resolution::ByName),
                }
            }
            (Handled::Untyped, Runs::Closure(_) | Runs::Unknown) => (None, Resolution::ByName),
        };
    }

    fn exception(
        &mut self,
        path: &str,
        origin: &Origin,
        receiver: &Receiver,
        handling: Handling,
        handled: &Handled,
        runs: &Runs,
    ) {
        let Some(classes) = self.classes(receiver) else {
            return;
        };
        let configures = classes.iter().any(|class| {
            return [EXCEPTIONS, HANDLER].iter().any(|configured| {
                return self.hierarchy.exists(configured)
                    && self.hierarchy.exists(class)
                    && self.hierarchy.is(class, configured);
            });
        });
        if !configures {
            return;
        }
        let (handled, resolution) = self.handled(runs, handled);
        self.reach(
            path,
            origin,
            runs,
            Reached {
                reach: Reach::Exception { handling, handled },
                resolution,
                callable: None,
            },
        );
    }

    fn registration(&mut self, path: &str, origin: &Origin, registers: &Registers) {
        match registers {
            Registers::Macro {
                receiver,
                through,
                name,
                runs,
            } => {
                let stores = self.stores(receiver);
                let name = match name {
                    Name::Literal(literal) => Some(literal.clone()),
                    Name::Config(_) | Name::Unknown => None,
                };
                let global = match through {
                    Through::Class => true,
                    Through::Instance => self.registers_statically(receiver),
                };
                let resolution = match (&stores, &name, global) {
                    (Stores::Known(_), Some(_), true) => Resolution::Typed,
                    _ => Resolution::ByName,
                };
                if let Runs::Closure(closed) = runs
                    && let Some(binding) = self.macro_binding(receiver, *through)
                {
                    self.bind(path, *closed, binding);
                }
                self.reach(
                    path,
                    origin,
                    runs,
                    Reached {
                        reach: Reach::Macro { stores, name },
                        resolution,
                        callable: None,
                    },
                );
            }
            Registers::Mixin {
                receiver,
                through,
                mixin,
            } => match mixin {
                Some(mixin) => {
                    let global = match through {
                        Through::Class => true,
                        Through::Instance => self.registers_statically(receiver),
                    };
                    self.mixin(receiver, mixin, global);
                }
                None => self.unattributed(path, origin, "a mixin"),
            },
            Registers::Extension {
                receiver,
                extension,
                name,
                runs,
            } => {
                if let (Extension::Driver, Runs::Closure(closed)) = (extension, runs)
                    && let Some(binding) = self.driver_binding(receiver)
                {
                    self.bind(path, *closed, binding);
                }
                self.extension(path, origin, receiver, *extension, name, runs);
            }
            Registers::Exception {
                receiver,
                handling,
                handled,
                runs,
            } => {
                self.exception(path, origin, receiver, *handling, handled, runs);
            }
            Registers::Booting { runs } => self.booting(origin, runs),
        }
    }

    fn booting(&mut self, origin: &Origin, runs: &Runs) {
        let (Origin::Member(owner), Runs::Method { class, method }) = (origin, runs) else {
            return;
        };
        let booted: Vec<Reached> = self
            .members
            .get(&key(&owner.class, &owner.method))
            .into_iter()
            .flatten()
            .filter(|reached| return matches!(reached.reach, Reach::Provider { .. }))
            .cloned()
            .collect();
        for reached in booted {
            self.reach_member(class, method, reached);
        }
    }

    fn log_callbacks(&mut self) {
        let Instances::Configured {
            collection,
            default,
            ..
        } = LOG.instances
        else {
            return;
        };
        let fallback = self.configuration.get(default);
        for (channel, value) in entries(&self.configuration.get(collection)) {
            let Key::Text(channel) = channel else {
                continue;
            };
            let named = vec![(channel.clone(), Resolution::Typed)];
            let selection = Selection {
                family: &LOG,
                managers: vec![LOG.manager.to_owned()],
                default: Self::matching(&fallback, &named),
                chosen: Chosen::Named(named),
                fixed: Vec::new(),
            };
            let (drivers, _) = texts(&field(&value, "driver"));
            let mut callbacks: Vec<(String, String)> = Vec::new();
            if drivers.iter().any(|driver| return driver == CUSTOM_DRIVER) {
                let (via, _) = texts(&field(&value, "via"));
                callbacks.extend(
                    via.into_iter()
                        .map(|class| return (class, "via"))
                        .map(|(class, slot)| return (class, slot.to_owned())),
                );
            }
            let (taps, _) = listed(&field(&value, "tap"));
            callbacks.extend(taps.into_iter().map(|tap| {
                let class = tap
                    .split_once(TAP_ARGUMENTS)
                    .map_or(tap.as_str(), |(class, _)| return class)
                    .to_owned();
                return (class, "tap".to_owned());
            }));
            for (class, slot) in callbacks {
                self.reach_member(
                    &class,
                    INVOKE,
                    Reached {
                        reach: Reach::Configured {
                            key: format!("logging.channels.{channel}.{slot}"),
                            selection: selection.clone(),
                        },
                        resolution: Resolution::Typed,
                        callable: None,
                    },
                );
            }
        }
    }

    fn octane_listeners(&mut self) {
        for (event, value) in entries(&self.configuration.get(OCTANE_LISTENERS)) {
            let Key::Text(event) = event else {
                continue;
            };
            let (listeners, _) = listed(&value);
            for listener in listeners {
                let declares = |method: &str| {
                    return self
                        .codebase()
                        .get_declaring_method_class(listener.as_bytes(), method.as_bytes())
                        .is_some();
                };
                let method = if !declares(HANDLE) && declares(INVOKE) {
                    INVOKE
                } else {
                    HANDLE
                };
                let event = self.original(&event);
                self.reach_member(
                    &listener,
                    method,
                    Reached {
                        reach: Reach::Listens {
                            key: format!("{OCTANE_LISTENERS}.{event}"),
                            event,
                        },
                        resolution: Resolution::Typed,
                        callable: None,
                    },
                );
            }
        }
    }

    fn providers(&mut self, registered: &RegisteredProviders) {
        for provider in registered.providers() {
            let class = self.original(&provider.class);
            let certainty = match provider.condition {
                Condition::Always => Certainty::Always,
                Condition::Conditional => Certainty::Conditional,
            };
            let deferred = self
                .codebase()
                .class_implements(class.as_bytes(), DEFERRABLE);
            let loading = if deferred {
                let listed = |method: &str, lists: &BTreeMap<String, Vec<String>>| {
                    let (declaring, _) = self.declaring(&class, method);
                    return lists
                        .iter()
                        .find(|(declared, _)| return declared.eq_ignore_ascii_case(&declaring))
                        .map(|(_, listed)| {
                            return listed
                                .iter()
                                .map(|name| return self.original(name))
                                .collect::<Vec<String>>();
                        });
                };
                Loading::Deferred {
                    services: listed(PROVIDES, &self.collected.provides),
                    events: listed(WHEN, &self.collected.when).unwrap_or_default(),
                }
            } else {
                Loading::Eager
            };
            for phase in [Phase::Register, Phase::Boot] {
                if self
                    .codebase()
                    .get_declaring_method_class(class.as_bytes(), phase.method().as_bytes())
                    .is_none()
                {
                    continue;
                }
                self.reach_member(
                    &class,
                    phase.method(),
                    Reached {
                        reach: Reach::Provider {
                            provider: class.clone(),
                            phase,
                            certainty,
                            loading: loading.clone(),
                        },
                        resolution: Resolution::Typed,
                        callable: None,
                    },
                );
            }
        }
    }
}

impl Registrations {
    pub(crate) fn resolve(inputs: Inputs<'_>) -> Self {
        let mut collected = Collected::default();
        for source in inputs.sources {
            collected.extend(source.record.hooks.registrations().clone());
        }
        let configuration = inputs.base.configuration(
            inputs
                .sources
                .iter()
                .map(|source| return (source.path.as_str(), &source.file)),
        );
        let mut resolving = Resolving {
            hierarchy: Hierarchy(inputs.codebase),
            sources: inputs.sources,
            lines: BTreeMap::new(),
            forwards: inputs.forwards,
            containers: &inputs.containers,
            configuration,
            collected,
            members: BTreeMap::new(),
            scripts: BTreeMap::new(),
            functions: BTreeMap::new(),
            bound: BTreeMap::new(),
            mixed: BTreeMap::new(),
            untyped: Vec::new(),
        };
        resolving.providers(inputs.registered);
        for source in inputs.sources {
            for registration in source.record.hooks.registrations().registrations() {
                resolving.registration(&source.path, &registration.origin, &registration.registers);
            }
        }
        resolving.log_callbacks();
        resolving.octane_listeners();
        let Resolving {
            members,
            scripts,
            functions,
            bound,
            mixed,
            configuration,
            untyped,
            ..
        } = resolving;
        return Self {
            members,
            scripts,
            functions,
            bound,
            mixed,
            forwards: inputs.forwards.clone(),
            base: inputs.base,
            configuration,
            untyped,
        };
    }

    pub(crate) const fn base(&self) -> &Base {
        return &self.base;
    }

    pub(crate) fn reaching(&self, class: &str, method: &str) -> &[Reached] {
        return self
            .members
            .get(&key(class, method))
            .map_or(&[], Vec::as_slice);
    }

    pub(crate) fn bound(&self, path: &str) -> &[(Closed, Binding)] {
        return self.bound.get(path).map_or(&[], Vec::as_slice);
    }

    pub(crate) fn mixed(&self, class: &str, method: &str) -> Option<&Binding> {
        return self.mixed.get(&key(class, method));
    }

    pub(crate) fn reaching_function(&self, function: &str) -> &[Reached] {
        return self
            .functions
            .get(&function.trim_start_matches('\\').to_ascii_lowercase())
            .map_or(&[], Vec::as_slice);
    }

    pub(crate) fn scripted(&self, path: &str) -> &[Reached] {
        return self.scripts.get(path).map_or(&[], Vec::as_slice);
    }

    pub(crate) fn untyped(&self) -> &[Untyped] {
        return &self.untyped;
    }

    pub(super) fn extended(
        &self,
        family: &Family,
        extensions: &[Extension],
    ) -> Option<BTreeSet<String>> {
        let mut names = BTreeSet::new();
        for reached in self
            .members
            .values()
            .chain(self.scripts.values())
            .chain(self.functions.values())
            .flatten()
        {
            let Reach::Driver {
                extension,
                driver,
                selection,
            } = &reached.reach
            else {
                continue;
            };
            if selection.family == family && extensions.contains(extension) {
                names.insert(driver.clone()?);
            }
        }
        return Some(names);
    }

    pub(crate) fn configured(&self, key: &str) -> Possible {
        return self.configuration.get(key);
    }

    pub(crate) fn aliases(
        &self,
        hierarchy: Hierarchy<'_>,
        reaches: impl Fn(&str) -> bool,
    ) -> BTreeSet<String> {
        return self
            .forwards
            .keys()
            .filter(|alias| {
                return Self::forwarded(hierarchy, &self.forwards, alias)
                    .iter()
                    .any(|class| return reaches(class));
            })
            .cloned()
            .collect();
    }

    fn forwarded(hierarchy: Hierarchy<'_>, forwards: &Forwards, alias: &str) -> Vec<String> {
        let mut seen: BTreeSet<String> = BTreeSet::from([alias.to_ascii_lowercase()]);
        let mut pending: Vec<String> = forwards.get(alias).cloned().unwrap_or_default();
        let mut reached = Vec::new();
        while let Some(class) = pending.pop() {
            if !seen.insert(class.to_ascii_lowercase()) {
                continue;
            }
            if let Some(targets) = forwards.get(&class.to_ascii_lowercase()) {
                pending.extend(targets.iter().cloned());
            }
            pending.extend(mixed_in(hierarchy, &class));
            reached.push(class);
        }
        return reached;
    }
}
