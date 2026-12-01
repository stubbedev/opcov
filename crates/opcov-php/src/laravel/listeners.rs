use std::collections::{BTreeMap, BTreeSet, HashMap};

use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::visibility::Visibility;
use mago_database::file::{File, FileId, HasFileId};
use mago_word::Word;

use super::container::SERVICE_PROVIDER;
use super::descendants;
use super::evaluate::{Arguments, EVENT_SERVICE_PROVIDER, Evaluator, Found, Frame, normalized};
use super::providers::RegisteredProviders;
use super::values::{Callable, Key, Possible, Value};
use crate::analysis::{Analyses, Context};
use crate::eloquent::MODEL;
use crate::hierarchy::{Access, Hierarchy};
use crate::syntax::class_callback;
use crate::target::Resolution;
use crate::types::{Reading, classes_of};

const SUBSCRIBE: &str = "subscribe";
const LISTENS: &str = "listens";
const LISTEN_PROPERTY: &str = "listen";
const SUBSCRIBE_PROPERTY: &str = "subscribe";
const SHOULD_DISCOVER: &str = "shouldDiscoverEvents";
const DISCOVER_WITHIN: &str = "discoverEventsWithin";
const SHOULD_BE_DISCOVERED: &str = "shouldBeDiscovered";
const DISCOVERABLE: &str = "Illuminate\\Contracts\\Events\\ShouldBeDiscovered";
const DEFAULT_DISCOVERY: &str = "app/Listeners";
const DEFAULT_METHOD: &str = "handle";
const INVOKE: &str = "__invoke";
const BEFORE_BOOTING: [&str; 2] = ["__construct", "register"];
const OBSERVABLE_EVENTS: &str = "getObservableEvents";
const HAS_EVENTS: &str = "Illuminate\\Database\\Eloquent\\Concerns\\HasEvents";
const WILDCARD: char = '*';

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Listened {
    Name(String),
    Pattern(String),
    Any,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Invocation {
    Resolved,
    Direct,
    Enclosing,
    Function,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
struct Handler {
    class: Option<String>,
    method: Option<String>,
    invocation: Invocation,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
struct Registration {
    events: Vec<Listened>,
    handler: Handler,
    resolution: Resolution,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Listeners {
    registrations: Vec<Registration>,
    observables: BTreeMap<String, Observables>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Observed {
    Listed(Resolution),
    Unlisted,
}

#[derive(Debug, Clone, Default)]
struct Observables {
    known: BTreeSet<String>,
    open: bool,
}

impl Observables {
    fn of(returned: &Possible) -> Self {
        let mut observables = Self::default();
        for alternative in returned.iter() {
            let Value::Array(entries) = alternative else {
                observables.open = true;
                continue;
            };
            for (_, event) in entries {
                for event in event.iter() {
                    match event {
                        Value::Text(event) => {
                            observables.known.insert(event.clone());
                        }
                        _ => observables.open = true,
                    }
                }
            }
        }
        return observables;
    }
}

pub(crate) fn matches_pattern(pattern: &str, name: &str) -> bool {
    if pattern == name {
        return true;
    }
    let mut pieces = pattern.split(WILDCARD);
    let Some(first) = pieces.next() else {
        return false;
    };
    let Some(mut rest) = name.strip_prefix(first) else {
        return false;
    };
    let pieces: Vec<&str> = pieces.collect();
    let Some((last, middle)) = pieces.split_last() else {
        return false;
    };
    for piece in middle {
        let Some((_, after)) = rest.split_once(piece) else {
            return false;
        };
        rest = after;
    }
    return rest.ends_with(last);
}

fn listened(name: &str) -> Listened {
    if name.contains(WILDCARD) {
        return Listened::Pattern(name.to_owned());
    }
    return Listened::Name(name.to_owned());
}

fn events_of(value: &Value) -> Vec<Listened> {
    return match value {
        Value::Text(name) => vec![listened(name)],
        Value::Int(number) => vec![Listened::Name(number.to_string())],
        Value::Array(entries) => entries
            .iter()
            .flat_map(|(_, element)| return element.iter())
            .flat_map(|element| {
                return match element {
                    Value::Text(name) => vec![listened(name)],
                    Value::Int(number) => vec![Listened::Name(number.to_string())],
                    Value::Unknown => vec![Listened::Any],
                    _ => Vec::new(),
                };
            })
            .collect(),
        Value::Unknown | Value::Object(_) => vec![Listened::Any],
        Value::Null
        | Value::Bool(_)
        | Value::Dispatcher
        | Value::Closure { .. }
        | Value::Method(_)
        | Value::Function(_)
        | Value::Builder(_) => Vec::new(),
    };
}

fn function_handler(name: &str) -> Handler {
    return Handler {
        class: None,
        method: Some(name.trim_start_matches('\\').to_owned()),
        invocation: Invocation::Function,
    };
}

fn key_events(key: &Key) -> Listened {
    return match key {
        Key::Text(name) => listened(name),
        Key::Int(number) => Listened::Name(number.to_string()),
        Key::Unknown => Listened::Any,
    };
}

fn element(entries: &[(Key, Possible)], position: i64) -> Possible {
    let mut found = Possible::default();
    for (key, value) in entries {
        if *key == Key::Int(position) || *key == Key::Unknown {
            found.join(value.clone());
        }
    }
    return found;
}

fn handlers(value: &Value) -> Vec<Handler> {
    let unknown = Handler {
        class: None,
        method: None,
        invocation: Invocation::Resolved,
    };
    return match value {
        Value::Text(callback) => {
            let (class, method) = class_callback(callback)
                .unwrap_or_else(|| return (callback.trim_start_matches('\\'), DEFAULT_METHOD));
            vec![Handler {
                class: Some(class.to_owned()),
                method: Some(method.to_owned()),
                invocation: Invocation::Resolved,
            }]
        }
        Value::Array(entries) => {
            let methods = element(entries, 1);
            let mut found = Vec::new();
            for callee in element(entries, 0).iter() {
                let (class, invocation) = match callee {
                    Value::Text(class) => (
                        Some(class.trim_start_matches('\\').to_owned()),
                        Invocation::Resolved,
                    ),
                    Value::Object(class) => (Some(class.clone()), Invocation::Direct),
                    Value::Unknown => (None, Invocation::Resolved),
                    _ => continue,
                };
                for method in methods.iter() {
                    let method = match method {
                        Value::Text(method) => Some(method.clone()),
                        Value::Unknown => None,
                        _ => continue,
                    };
                    found.push(Handler {
                        class: class.clone(),
                        method,
                        invocation,
                    });
                }
            }
            found
        }
        Value::Method(member) => vec![Handler {
            class: Some(member.class.clone()),
            method: Some(member.method.clone()),
            invocation: Invocation::Direct,
        }],
        Value::Closure {
            within: Some(Callable::Method(member)),
            ..
        } => vec![Handler {
            class: Some(member.class.clone()),
            method: Some(member.method.clone()),
            invocation: Invocation::Enclosing,
        }],
        Value::Closure {
            within: Some(Callable::Function(function)),
            ..
        }
        | Value::Function(function) => vec![function_handler(function)],
        Value::Object(class) => vec![Handler {
            class: Some(class.clone()),
            method: Some(INVOKE.to_owned()),
            invocation: Invocation::Direct,
        }],
        Value::Unknown => vec![unknown],
        Value::Closure { within: None, .. }
        | Value::Null
        | Value::Bool(_)
        | Value::Int(_)
        | Value::Dispatcher
        | Value::Builder(_) => Vec::new(),
    };
}

#[derive(Debug, Clone)]
enum Paths {
    Known(BTreeSet<String>),
    Unknown,
}

impl Paths {
    fn of(value: &Possible) -> Self {
        let mut known = BTreeSet::new();
        for alternative in value.iter() {
            match alternative {
                Value::Text(path) => {
                    known.insert(normalized(path));
                }
                Value::Array(entries) => {
                    for (_, path) in entries {
                        for path in path.iter() {
                            match path {
                                Value::Text(path) => {
                                    known.insert(normalized(path));
                                }
                                _ => return Self::Unknown,
                            }
                        }
                    }
                }
                Value::Null => {}
                _ => return Self::Unknown,
            }
        }
        return Self::Known(known);
    }

    fn extend(&mut self, other: Self) {
        match (self, other) {
            (Self::Known(paths), Self::Known(other)) => paths.extend(other),
            (this, _) => *this = Self::Unknown,
        }
    }

    fn contains(&self, path: &str) -> bool {
        let Self::Known(patterns) = self else {
            return true;
        };
        let parts: Vec<&str> = path.split('/').collect();
        return patterns.iter().any(|pattern| {
            let pattern: Vec<&str> = pattern
                .split('/')
                .filter(|part| return !part.is_empty())
                .collect();
            return parts.len() > pattern.len()
                && pattern
                    .iter()
                    .zip(&parts)
                    .all(|(pattern, part)| return matches_pattern(pattern, part));
        });
    }
}

struct Discovery {
    paths: Paths,
    resolution: Resolution,
}

struct Building<'b> {
    codebase: &'b CodebaseMetadata,
    evaluator: Evaluator<'b>,
    files: &'b HashMap<FileId, &'b File>,
    registrations: BTreeSet<Registration>,
}

fn certainty(value: &Possible, wanted: &Value) -> Option<Resolution> {
    if !value.contains(wanted) {
        return value
            .contains(&Value::Unknown)
            .then_some(Resolution::ByName);
    }
    let only = value.iter().all(|alternative| return alternative == wanted);
    return Some(if only {
        Resolution::Typed
    } else {
        Resolution::ByName
    });
}

impl Building<'_> {
    const fn hierarchy(&self) -> Hierarchy<'_> {
        return Hierarchy(self.codebase);
    }

    fn original(&self, class: &str) -> Option<String> {
        return self
            .codebase
            .get_class_like(class.as_bytes())
            .map(|metadata| return metadata.original_name.to_string());
    }

    fn declared_by_framework(&self, class: &str, method: &str) -> bool {
        return self
            .codebase
            .get_declaring_method_class(class.as_bytes(), method.as_bytes())
            .is_some_and(|declaring| {
                return declaring
                    .as_bytes()
                    .eq_ignore_ascii_case(EVENT_SERVICE_PROVIDER.as_bytes());
            });
    }

    fn method_exists(&self, class: &str, method: &str) -> bool {
        return self
            .codebase
            .get_declaring_method_class(class.as_bytes(), method.as_bytes())
            .is_some();
    }

    fn in_sources(&self, class: &str) -> bool {
        return self
            .codebase
            .get_class_like(class.as_bytes())
            .is_some_and(|metadata| return self.files.contains_key(&metadata.span.file_id));
    }

    fn call(&self, class: &str, method: &str, frame: Frame) -> Possible {
        return self
            .evaluator
            .call(class, method, frame)
            .unwrap_or_else(Possible::unknown);
    }

    fn own_frame(class: &str) -> Frame {
        return Frame {
            arguments: Some(Arguments::default()),
            ..Frame::of(Some(class))
        };
    }

    fn add(&mut self, events: &[Listened], handlers: Vec<Handler>, resolution: Resolution) {
        if events.is_empty() {
            return;
        }
        for handler in handlers {
            self.registrations.insert(Registration {
                events: events.to_vec(),
                handler,
                resolution,
            });
        }
    }

    fn listen(&mut self, events: &Possible, listener: Option<&Possible>, resolution: Resolution) {
        for event in events.iter() {
            if let Value::Closure { events: types, .. } = event {
                let types: Vec<Listened> = types
                    .iter()
                    .map(|name| return Listened::Name(name.clone()))
                    .collect();
                self.add(&types, handlers(event), resolution);
                continue;
            }
            let Some(listener) = listener else {
                continue;
            };
            let heard = events_of(event);
            for alternative in listener.iter() {
                self.add(&heard, handlers(alternative), resolution);
            }
        }
    }

    fn subscribed(&mut self, subscriber: &str, returned: &Possible, resolution: Resolution) {
        for alternative in returned.iter() {
            let entries = match alternative {
                Value::Array(entries) => entries,
                Value::Unknown => {
                    self.add(
                        &[Listened::Any],
                        vec![Handler {
                            class: None,
                            method: None,
                            invocation: Invocation::Resolved,
                        }],
                        Resolution::ByName,
                    );
                    continue;
                }
                _ => continue,
            };
            for (key, listeners) in entries {
                let events = vec![key_events(key)];
                for wrapped in listeners.iter() {
                    let elements: Vec<Value> = match wrapped {
                        Value::Array(elements) => elements
                            .iter()
                            .flat_map(|(_, element)| return element.iter().cloned())
                            .collect(),
                        other => vec![other.clone()],
                    };
                    for listener in elements {
                        let found = match &listener {
                            Value::Text(method) if self.method_exists(subscriber, method) => {
                                vec![Handler {
                                    class: Some(subscriber.to_owned()),
                                    method: Some(method.clone()),
                                    invocation: Invocation::Resolved,
                                }]
                            }
                            other => handlers(other),
                        };
                        self.add(&events, found, resolution);
                    }
                }
            }
        }
    }

    fn drain(
        &mut self,
        resolution: Resolution,
        subscribers: &mut Vec<(Possible, Resolution)>,
        discovery: &mut Settings,
    ) {
        let found = self.evaluator.take();
        self.handle(found, resolution, subscribers, discovery);
    }

    fn registered_state(
        &mut self,
        provider: &str,
        subscribers: &mut Vec<(Possible, Resolution)>,
        discovery: &mut Settings,
    ) {
        let mut state = BTreeMap::new();
        for method in BEFORE_BOOTING {
            let frame = Frame {
                properties: state.clone(),
                ..Self::own_frame(provider)
            };
            if let Some((_, properties)) = self.evaluator.call_state(provider, method, frame) {
                state = properties;
            }
        }
        for (property, value) in state {
            if property == LISTEN_PROPERTY || property == SUBSCRIBE_PROPERTY {
                self.evaluator.assume(provider, &property, value);
            }
        }
        let found = self.evaluator.take();
        self.handle(found, Resolution::Typed, subscribers, discovery);
    }

    fn handle(
        &mut self,
        found: Vec<Found>,
        resolution: Resolution,
        subscribers: &mut Vec<(Possible, Resolution)>,
        discovery: &mut Settings,
    ) {
        for found in found {
            match found {
                Found::Listen { events, listener } => {
                    self.listen(&events, listener.as_ref(), resolution);
                }
                Found::Subscribe(subscriber) => subscribers.push((subscriber, resolution)),
                Found::DisableDiscovery => discovery.disabled = true,
                Found::DiscoveryPaths { replaces, paths } => {
                    let paths = Paths::of(&paths);
                    match (&mut discovery.paths, replaces) {
                        (Some(current), false) => current.extend(paths),
                        (slot, _) => *slot = Some(paths),
                    }
                }
                Found::Configured => discovery.configured = true,
                Found::GuessesClassNames => discovery.guessed = true,
                Found::Give { .. } | Found::Property { .. } => {}
                Found::WithEvents(argument) => {
                    discovery.configured = true;
                    let Some(argument) = argument else {
                        continue;
                    };
                    if argument.contains(&Value::Bool(false)) {
                        discovery.disabled = true;
                    }
                    if argument
                        .iter()
                        .any(|value| return !matches!(value, Value::Bool(_)))
                    {
                        discovery.paths = Some(Paths::of(&argument));
                    }
                }
            }
        }
    }

    fn providers(&self, registered: &RegisteredProviders) -> Vec<String> {
        let mut found: Vec<String> = Vec::new();
        for provider in registered.classes() {
            let Some(metadata) = self.codebase.get_class_like(provider.as_bytes()) else {
                continue;
            };
            let name = metadata.original_name.to_string();
            if metadata.kind.is_class()
                && !metadata.flags.is_abstract()
                && self.hierarchy().is(&name, EVENT_SERVICE_PROVIDER)
                && !found.contains(&name)
            {
                found.push(name);
            }
        }
        return found;
    }

    fn declared_in(&self, files: &BTreeSet<FileId>) -> HashMap<FileId, Vec<String>> {
        let mut declared: HashMap<FileId, Vec<String>> = HashMap::new();
        #[expect(
            clippy::iter_over_hash_type,
            reason = "each file's classes only answer whether any of them runs, which no order changes"
        )]
        for metadata in self.codebase.class_likes.values() {
            if metadata.kind.is_class() && files.contains(&metadata.span.file_id) {
                declared
                    .entry(metadata.span.file_id)
                    .or_default()
                    .push(metadata.original_name.to_string());
            }
        }
        return declared;
    }

    fn runs(&self, registered: &RegisteredProviders, declared: Option<&Vec<String>>) -> bool {
        let Some(declared) = declared else {
            return true;
        };
        return declared.is_empty()
            || declared.iter().any(|class| {
                return registered.executed(class).is_some()
                    || !self
                        .codebase
                        .is_instance_of(class.as_bytes(), SERVICE_PROVIDER);
            });
    }

    fn property(&self, class: &str, property: &str) -> Possible {
        return self
            .evaluator
            .property(class, property)
            .unwrap_or_else(Possible::unknown);
    }

    fn provider_listens(&mut self, provider: &str) {
        if !self.method_exists(provider, LISTENS) {
            return;
        }
        let mapping = if self.declared_by_framework(provider, LISTENS) {
            self.property(provider, LISTEN_PROPERTY)
        } else {
            self.call(provider, LISTENS, Self::own_frame(provider))
        };
        self.mapped(&mapping);
    }

    fn cached_listens(&mut self, cache: &Possible, provider: &str) {
        let mut mapping = Possible::default();
        for alternative in cache.iter() {
            let Value::Array(entries) = alternative else {
                mapping.join(Possible::unknown());
                continue;
            };
            for (key, events) in entries {
                match key {
                    Key::Text(cached) if cached.eq_ignore_ascii_case(provider) => {
                        mapping.join(events.clone());
                    }
                    Key::Unknown => mapping.join(events.clone()),
                    Key::Text(_) | Key::Int(_) => {}
                }
            }
        }
        self.mapped(&mapping);
    }

    fn mapped(&mut self, mapping: &Possible) {
        for alternative in mapping.iter() {
            let entries = match alternative {
                Value::Array(entries) => entries.clone(),
                Value::Unknown => vec![(Key::Unknown, Possible::unknown())],
                _ => continue,
            };
            for (key, listeners) in entries {
                let events = Possible::of(super::values::key_value(&key));
                for listeners in listeners.iter() {
                    let elements = match listeners {
                        Value::Array(elements) => elements
                            .iter()
                            .map(|(_, element)| return element.clone())
                            .collect(),
                        Value::Unknown => vec![Possible::unknown()],
                        _ => Vec::new(),
                    };
                    for element in elements {
                        self.listen(&events, Some(&element), Resolution::Typed);
                    }
                }
            }
        }
    }

    fn provider_discovery(&self, provider: &str, global: &Paths) -> Option<Discovery> {
        if self.declared_by_framework(provider, SHOULD_DISCOVER)
            || !self.method_exists(provider, SHOULD_DISCOVER)
            || !self.method_exists(provider, DISCOVER_WITHIN)
        {
            return None;
        }
        let should = self.call(provider, SHOULD_DISCOVER, Self::own_frame(provider));
        let resolution = certainty(&should, &Value::Bool(true))?;
        let paths = if self.declared_by_framework(provider, DISCOVER_WITHIN) {
            global.clone()
        } else {
            Paths::of(&self.call(provider, DISCOVER_WITHIN, Self::own_frame(provider)))
        };
        return Some(Discovery { paths, resolution });
    }

    fn subscribe(
        &mut self,
        subscriber: &str,
        resolution: Resolution,
        pending: &mut Vec<(Possible, Resolution)>,
        discovery: &mut Settings,
    ) {
        let frame = Frame {
            arguments: Some(Arguments::positional(vec![Possible::of(Value::Dispatcher)])),
            ..Frame::of(Some(subscriber))
        };
        let returned = self.evaluator.call(subscriber, SUBSCRIBE, frame);
        self.drain(resolution, pending, discovery);
        let Some(returned) = returned else {
            self.add(
                &[Listened::Any],
                vec![Handler {
                    class: Some(subscriber.to_owned()),
                    method: None,
                    invocation: Invocation::Resolved,
                }],
                Resolution::ByName,
            );
            return;
        };
        self.subscribed(subscriber, &returned, resolution);
    }

    fn potential_subscribers(&self) -> Vec<String> {
        let mut found: Vec<String> = self
            .codebase
            .class_likes
            .values()
            .filter(|metadata| {
                let class = metadata.original_name.to_string();
                return metadata.kind.is_class()
                    && !metadata.flags.is_abstract()
                    && self.in_sources(&class)
                    && self
                        .codebase
                        .get_method(class.as_bytes(), SUBSCRIBE.as_bytes())
                        .and_then(|method| return method.method_metadata.as_ref())
                        .is_some_and(|method| return method.visibility == Visibility::Public);
            })
            .map(|metadata| return metadata.original_name.to_string())
            .collect();
        found.sort();
        return found;
    }

    fn subscribers(&mut self, mut pending: Vec<(Possible, Resolution)>, discovery: &mut Settings) {
        let mut done: BTreeMap<String, Resolution> = BTreeMap::new();
        let mut open = false;
        while let Some((subscriber, resolution)) = pending.pop() {
            for alternative in subscriber.iter() {
                let class = match alternative {
                    Value::Text(class) | Value::Object(class) => {
                        class.trim_start_matches('\\').to_owned()
                    }
                    Value::Unknown => {
                        open = true;
                        continue;
                    }
                    _ => continue,
                };
                let Some(class) = self.original(&class) else {
                    continue;
                };
                let resolution = if subscriber.iter().count() > 1 {
                    Resolution::ByName.max(resolution)
                } else {
                    resolution
                };
                if done
                    .get(&class)
                    .is_some_and(|previous| return *previous <= resolution)
                {
                    continue;
                }
                done.insert(class.clone(), resolution);
                self.subscribe(&class, resolution, &mut pending, discovery);
            }
            if pending.is_empty() && open {
                open = false;
                for class in self.potential_subscribers() {
                    if !done.contains_key(&class) {
                        pending.push((Possible::text(&class), Resolution::ByName));
                    }
                }
            }
        }
    }

    fn observables(&self) -> BTreeMap<String, Observables> {
        let mut found = BTreeMap::new();
        for model in descendants(self.codebase, MODEL.as_bytes()) {
            let model = model.to_string();
            let overridden = self
                .codebase
                .get_declaring_method_class(model.as_bytes(), OBSERVABLE_EVENTS.as_bytes())
                .is_some_and(|declaring| {
                    return !declaring
                        .as_bytes()
                        .eq_ignore_ascii_case(HAS_EVENTS.as_bytes())
                        && !declaring.as_bytes().eq_ignore_ascii_case(MODEL.as_bytes());
                });
            if !overridden {
                continue;
            }
            let returned = self.call(&model, OBSERVABLE_EVENTS, Self::own_frame(&model));
            found.insert(model.to_ascii_lowercase(), Observables::of(&returned));
        }
        return found;
    }

    fn discover(
        &mut self,
        settings: &Settings,
        providers: &[String],
        cache: Option<&Possible>,
        paths_of: &HashMap<FileId, String>,
    ) {
        let framework = settings.configured && !settings.disabled;
        if let Some(cache) = cache {
            if framework {
                self.cached_listens(cache, EVENT_SERVICE_PROVIDER);
            }
            return;
        }
        let global = settings
            .paths
            .clone()
            .unwrap_or_else(|| return Paths::Known(BTreeSet::from([DEFAULT_DISCOVERY.to_owned()])));
        let mut discoveries: Vec<Discovery> = providers
            .iter()
            .filter_map(|provider| return self.provider_discovery(provider, &global))
            .collect();
        if framework {
            discoveries.push(Discovery {
                paths: global,
                resolution: Resolution::Typed,
            });
        }
        for mut discovery in discoveries {
            if settings.guessed {
                discovery.resolution = Resolution::ByName;
            }
            self.discovered(&discovery, paths_of);
        }
    }

    fn discovered(&mut self, discovery: &Discovery, paths_of: &HashMap<FileId, String>) {
        let classes: Vec<(String, FileId)> = self
            .codebase
            .class_likes
            .values()
            .filter(|metadata| return metadata.kind.is_class() && !metadata.flags.is_abstract())
            .map(|metadata| return (metadata.original_name.to_string(), metadata.span.file_id))
            .collect();
        for (class, file) in classes {
            let Some(path) = paths_of.get(&file) else {
                continue;
            };
            if !discovery.paths.contains(path) {
                continue;
            }
            let mut resolution = match discovery.paths {
                Paths::Known(_) => discovery.resolution,
                Paths::Unknown => Resolution::ByName,
            };
            if self
                .codebase
                .class_implements(class.as_bytes(), DISCOVERABLE.as_bytes())
            {
                let should = self.call(&class, SHOULD_BE_DISCOVERED, Self::own_frame(&class));
                let Some(certain) = certainty(&should, &Value::Bool(true)).or_else(|| {
                    return (!should.contains(&Value::Bool(false))).then_some(Resolution::ByName);
                }) else {
                    continue;
                };
                resolution = resolution.max(certain);
            }
            self.discovered_methods(&class, resolution);
        }
    }

    fn discovered_methods(&mut self, class: &str, resolution: Resolution) {
        let Some(metadata) = self.codebase.get_class_like(class.as_bytes()) else {
            return;
        };
        let mut methods: Vec<Word> = metadata.declaring_method_ids.keys().copied().collect();
        methods.sort();
        for method in methods {
            let Some(function) = self
                .codebase
                .get_method(class.as_bytes(), method.as_bytes())
            else {
                continue;
            };
            let name = function.original_name.to_string();
            let public = function
                .method_metadata
                .as_ref()
                .is_some_and(|method| return method.visibility == Visibility::Public);
            if !public || !(name.starts_with(DEFAULT_METHOD) || name == INVOKE) {
                continue;
            }
            let Some(parameter) = function.parameters.first() else {
                continue;
            };
            let events: Vec<Listened> =
                parameter
                    .type_declaration_metadata
                    .as_ref()
                    .map_or_else(Vec::new, |declared| {
                        return classes_of(&declared.type_union, Some(class), Reading::Objects)
                            .known()
                            .iter()
                            .cloned()
                            .map(Listened::Name)
                            .collect();
                    });
            self.add(
                &events,
                vec![Handler {
                    class: Some(class.to_owned()),
                    method: Some(name),
                    invocation: Invocation::Resolved,
                }],
                resolution,
            );
        }
    }
}

#[derive(Default)]
struct Settings {
    configured: bool,
    disabled: bool,
    guessed: bool,
    paths: Option<Paths>,
}

pub(crate) struct Sources<'r> {
    pub(crate) files: &'r [&'r File],
    pub(crate) marked: &'r [&'r File],
    pub(crate) bootstrap: Option<&'r File>,
    pub(crate) registered: &'r RegisteredProviders,
}

impl Listeners {
    pub(crate) fn collect(context: &Context<'_>, sources: &Sources<'_>) -> Self {
        let files: HashMap<FileId, &File> = sources
            .files
            .iter()
            .map(|file| return (file.file_id(), *file))
            .collect();
        let arena = LocalArena::new();
        let analyses = Analyses::new(
            context,
            &arena,
            sources
                .registered
                .loaded()
                .iter()
                .chain(sources.files.iter().copied()),
        );
        let paths_of: HashMap<FileId, String> = sources
            .files
            .iter()
            .map(|file| {
                return (
                    file.file_id(),
                    String::from_utf8_lossy(file.name.as_ref()).into_owned(),
                );
            })
            .collect();
        let mut building = Building {
            codebase: context.metadata,
            evaluator: Evaluator::new(&analyses),
            files: &files,
            registrations: BTreeSet::new(),
        };
        let mut subscribers = Vec::new();
        let mut settings = Settings::default();
        let marked_ids: BTreeSet<FileId> = sources
            .marked
            .iter()
            .map(|file| return file.file_id())
            .collect();
        let declared = building.declared_in(&marked_ids);
        let running: Vec<&File> = sources
            .marked
            .iter()
            .copied()
            .filter(|file| return building.runs(sources.registered, declared.get(&file.file_id())))
            .collect();
        for file in running.into_iter().chain(sources.bootstrap) {
            building.evaluator.registrations_in(file);
            building.drain(Resolution::Typed, &mut subscribers, &mut settings);
        }
        let providers = building.providers(sources.registered);
        for provider in &providers {
            building.registered_state(provider, &mut subscribers, &mut settings);
        }
        let cache = sources
            .registered
            .events()
            .map(|file| return building.evaluator.returned(file));
        for provider in &providers {
            match &cache {
                Some(cache) => building.cached_listens(cache, provider),
                None => building.provider_listens(provider),
            }
            for listed in building.property(provider, SUBSCRIBE_PROPERTY).iter() {
                match listed {
                    Value::Array(entries) => subscribers.extend(
                        entries
                            .iter()
                            .map(|(_, subscriber)| return (subscriber.clone(), Resolution::Typed)),
                    ),
                    Value::Null => {}
                    other => subscribers.push((Possible::of(other.clone()), Resolution::Typed)),
                }
            }
        }
        building.subscribers(subscribers, &mut settings);
        building.discover(&settings, &providers, cache.as_ref(), &paths_of);
        let observables = building.observables();
        return Self {
            registrations: building.registrations.into_iter().collect(),
            observables,
        };
    }

    fn reaches(
        codebase: &CodebaseMetadata,
        handler: &Handler,
        class: &str,
        method: &str,
    ) -> Option<Resolution> {
        let declares = |callee: &str, name: &str| {
            return codebase
                .get_declaring_method_class(callee.as_bytes(), name.as_bytes())
                .is_some_and(|declaring| {
                    return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                });
        };
        let invoked = |callee: &str, name: &str| {
            if handler.invocation == Invocation::Resolved
                && codebase
                    .get_declaring_method_class(callee.as_bytes(), name.as_bytes())
                    .is_none()
            {
                return INVOKE.to_owned();
            }
            return name.to_owned();
        };
        return match (&handler.class, &handler.method, handler.invocation) {
            (_, _, Invocation::Function) => None,
            (Some(owner), Some(name), Invocation::Enclosing) => (owner.eq_ignore_ascii_case(class)
                && name.eq_ignore_ascii_case(method))
            .then_some(Resolution::Typed),
            (Some(callee), Some(name), _) => {
                let invoked = invoked(callee, name);
                (invoked.eq_ignore_ascii_case(method) && declares(callee, &invoked))
                    .then_some(Resolution::Typed)
            }
            (None, Some(name), invocation) => (name.eq_ignore_ascii_case(method)
                || invocation == Invocation::Resolved && method.eq_ignore_ascii_case(INVOKE))
            .then_some(Resolution::ByName),
            (Some(callee), None, _) => declares(callee, method).then_some(Resolution::ByName),
            (None, None, _) => Some(Resolution::ByName),
        };
    }

    pub(crate) fn listened(
        &self,
        codebase: &CodebaseMetadata,
        class: &str,
        method: &str,
        access: &Access,
    ) -> Vec<(Listened, Resolution)> {
        return self.heard(|handler| {
            if *access != Access::Shared && handler.invocation != Invocation::Enclosing {
                return None;
            }
            return Self::reaches(codebase, handler, class, method);
        });
    }

    pub(crate) fn observable(&self, model: &str, event: &str) -> Option<Observed> {
        let observables = self.observables.get(&model.to_ascii_lowercase())?;
        if observables.known.contains(event) {
            return Some(Observed::Listed(Resolution::Typed));
        }
        if observables.open {
            return Some(Observed::Listed(Resolution::ByName));
        }
        return Some(Observed::Unlisted);
    }

    pub(crate) fn function_listened(&self, function: &str) -> Vec<(Listened, Resolution)> {
        let function = function.trim_start_matches('\\');
        return self.heard(|handler| {
            return match (&handler.class, &handler.method, handler.invocation) {
                (None, Some(name), Invocation::Function) => name
                    .eq_ignore_ascii_case(function)
                    .then_some(Resolution::Typed),
                (None, None, _) => Some(Resolution::ByName),
                _ => None,
            };
        });
    }

    fn heard(
        &self,
        reached: impl Fn(&Handler) -> Option<Resolution>,
    ) -> Vec<(Listened, Resolution)> {
        let mut found: BTreeMap<Listened, Resolution> = BTreeMap::new();
        for registration in &self.registrations {
            let Some(reached) = reached(&registration.handler) else {
                continue;
            };
            let resolution = reached.max(registration.resolution);
            for event in &registration.events {
                found
                    .entry(event.clone())
                    .and_modify(|kept| *kept = (*kept).min(resolution))
                    .or_insert(resolution);
            }
        }
        return found.into_iter().collect();
    }
}
