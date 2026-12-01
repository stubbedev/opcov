use std::collections::{BTreeMap, BTreeSet};
use std::path::{Path, PathBuf};

use mago_codex::metadata::CodebaseMetadata;
use mago_names::ResolvedNames;
use mago_syntax::cst::Program;
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::graph::{MiddlewareNames, middleware_names};
use crate::index::{Index, IndexError, Source};
use crate::members::Lines;
use crate::project::Project;
use crate::routes::{Action, Declared, Middleware, Precedence, Route, RouteTable, Routes};

mod collect;

const SERVICE_PROVIDER: &str = "Illuminate\\Support\\ServiceProvider";
pub(crate) const UNKNOWN: &str = "";
const INVOKE: &str = "__invoke";
const CALLBACK: char = '@';
const NAMESPACE: char = '\\';
const SLASH: char = '/';
const DOT: char = '.';
const PARAMETERS: char = ':';
const GET: &str = "GET";
const HEAD: &str = "HEAD";
const POST: &str = "POST";
const PUT: &str = "PUT";
const PATCH: &str = "PATCH";
const DELETE: &str = "DELETE";
const CREATE: &str = "create";
const EDIT: &str = "edit";
const RESOURCE_ACTIONS: [&str; 7] = [
    "index", "create", "store", "show", "edit", "update", "destroy",
];
const SINGLETON_ACTIONS: [&str; 3] = ["show", "edit", "update"];
const CREATABLE_ACTIONS: [&str; 3] = ["create", "store", "destroy"];
const DESTROYABLE_ACTIONS: [&str; 1] = ["destroy"];
const DEPTH: usize = 16;

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Text {
    Known(String),
    Unknown,
}

impl Text {
    fn known(&self) -> Option<&str> {
        return match self {
            Self::Known(known) => Some(known),
            Self::Unknown => None,
        };
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
struct Group {
    prefix: Option<Text>,
    name: Option<Text>,
    namespace: Option<Text>,
    controller: Option<Text>,
    domain: Option<Text>,
    middleware: Vec<Text>,
    excluded: Vec<Text>,
}

fn joined(left: Option<&Text>, right: &Text, join: impl Fn(&str, &str) -> String) -> Text {
    return match (left.map_or(Some(""), Text::known), right.known()) {
        (Some(left), Some(right)) => Text::Known(join(left, right)),
        _ => Text::Unknown,
    };
}

fn named_after(old: Option<&Text>, new: Option<&Text>) -> Option<Text> {
    let Some(old) = old else {
        return new.cloned();
    };
    let empty = Text::Known(String::new());
    return Some(joined(Some(old), new.unwrap_or(&empty), |old, new| {
        return format!("{old}{new}");
    }));
}

impl Group {
    const fn unknown() -> Self {
        return Self {
            prefix: Some(Text::Unknown),
            name: Some(Text::Unknown),
            namespace: Some(Text::Unknown),
            controller: Some(Text::Unknown),
            domain: Some(Text::Unknown),
            middleware: Vec::new(),
            excluded: Vec::new(),
        };
    }

    fn within(&self, old: &Self) -> Self {
        let namespace = match (&self.namespace, &old.namespace) {
            (Some(new), Some(old)) => Some(match (new.known(), old.known()) {
                (Some(new), _) if new.starts_with(NAMESPACE) => {
                    Text::Known(new.trim_matches(NAMESPACE).to_owned())
                }
                (Some(new), Some(old)) => Text::Known(format!(
                    "{}{NAMESPACE}{}",
                    old.trim_matches(NAMESPACE),
                    new.trim_matches(NAMESPACE)
                )),
                _ => Text::Unknown,
            }),
            (Some(new), None) => Some(new.known().map_or(Text::Unknown, |new| {
                return Text::Known(new.trim_matches(NAMESPACE).to_owned());
            })),
            (None, old) => old.clone(),
        };
        let prefix = self.prefix.as_ref().map_or_else(
            || return old.prefix.clone(),
            |new| {
                return Some(joined(old.prefix.as_ref(), new, |old, new| {
                    return format!(
                        "{}{SLASH}{}",
                        old.trim_matches(SLASH),
                        new.trim_matches(SLASH)
                    );
                }));
            },
        );
        let name = named_after(old.name.as_ref(), self.name.as_ref());
        let mut middleware = old.middleware.clone();
        middleware.extend(self.middleware.iter().cloned());
        let mut excluded = old.excluded.clone();
        excluded.extend(self.excluded.iter().cloned());
        return Self {
            prefix,
            name,
            namespace,
            controller: self
                .controller
                .clone()
                .or_else(|| return old.controller.clone()),
            domain: self.domain.clone().or_else(|| return old.domain.clone()),
            middleware,
            excluded,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
enum Handler {
    Pair { class: String, method: Text },
    Text(Text),
    Closure,
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Defined {
    methods: Vec<String>,
    uri: Text,
    handler: Handler,
    attributes: Group,
    names: Vec<Text>,
    prefixes: Vec<Text>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
enum Kind {
    Resource,
    Singleton,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
enum Names {
    Default,
    All(Text),
    Each(Vec<(Text, Text)>),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Resource {
    kind: Kind,
    name: Text,
    controller: Text,
    only: Option<Vec<Text>>,
    except: Option<Vec<Text>>,
    names: Names,
    prefix: Option<Text>,
    middleware: Vec<Text>,
    excluded: Vec<Text>,
    shallow: bool,
    creatable: bool,
    destroyable: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
enum Registration {
    Route(Defined),
    Resource(Resource),
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Registered {
    class: Option<String>,
    groups: Vec<Group>,
    registration: Registration,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Context {
    offset: u32,
    groups: Vec<Group>,
    file: Option<String>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct RouteScript {
    registered: Vec<Registered>,
    contexts: Vec<Context>,
}

impl RouteScript {
    pub(crate) fn extend(&mut self, other: Self) {
        self.registered.extend(other.registered);
        self.contexts.extend(other.contexts);
    }
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> RouteScript {
    let mut collecting = collect::Collecting::default();
    collect::Collector { names }.walk_program(program, &mut collecting);
    return collecting.script;
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct Loaded {
    pub(crate) includer: PathBuf,
    pub(crate) line: u32,
    pub(crate) files: Vec<PathBuf>,
}

struct Building<'s> {
    project: &'s Project,
    metadata: &'s CodebaseMetadata,
    by_path: BTreeMap<PathBuf, &'s Source>,
    loaders: BTreeMap<&'s Path, Vec<&'s Loaded>>,
    contexts: BTreeMap<PathBuf, Vec<Vec<Group>>>,
    names: MiddlewareNames,
}

fn trimmed(text: &str) -> &str {
    return text.trim_matches(SLASH);
}

fn router_prefix(prefix: &str, uri: &str) -> String {
    let joined = format!("{}{SLASH}{}", trimmed(prefix), trimmed(uri));
    let uri = trimmed(&joined);
    return if uri.is_empty() {
        SLASH.to_string()
    } else {
        uri.to_owned()
    };
}

fn route_prefix(prefix: &str, uri: &str) -> String {
    let joined = format!(
        "{}{SLASH}{}",
        prefix.trim_end_matches(SLASH),
        uri.trim_start_matches(SLASH)
    );
    return if joined == SLASH.to_string() {
        joined
    } else {
        trimmed(&joined).to_owned()
    };
}

fn wildcard(segment: &str) -> String {
    return format!("{{{}}}", segment.replace('-', "_"));
}

fn resource_uri(resource: &str) -> String {
    if !resource.contains(DOT) {
        return resource.to_owned();
    }
    let segments: Vec<&str> = resource.split(DOT).collect();
    let nested = segments
        .iter()
        .map(|segment| return format!("{segment}{SLASH}{}", wildcard(segment)))
        .collect::<Vec<String>>()
        .join("/");
    let last = segments
        .last()
        .map_or_else(String::new, |last| return wildcard(last));
    return nested.replace(&format!("{SLASH}{last}"), "");
}

fn listed(list: Option<&Vec<Text>>) -> Option<Vec<String>> {
    return list?
        .iter()
        .map(|text| return text.known().map(str::to_owned))
        .collect();
}

impl Resource {
    fn actions(&self) -> Vec<&'static str> {
        let defaults: Vec<&'static str> = match self.kind {
            Kind::Resource => RESOURCE_ACTIONS.to_vec(),
            Kind::Singleton if self.creatable => SINGLETON_ACTIONS
                .iter()
                .chain(&CREATABLE_ACTIONS)
                .copied()
                .collect(),
            Kind::Singleton if self.destroyable => SINGLETON_ACTIONS
                .iter()
                .chain(&DESTROYABLE_ACTIONS)
                .copied()
                .collect(),
            Kind::Singleton => SINGLETON_ACTIONS.to_vec(),
        };
        let only = listed(self.only.as_ref());
        let except = listed(self.except.as_ref());
        return defaults
            .into_iter()
            .filter(|action| {
                let kept = only
                    .as_ref()
                    .is_none_or(|only| return only.iter().any(|kept| return kept == action));
                let dropped = except.as_ref().is_some_and(|except| {
                    return except.iter().any(|dropped| return dropped == action);
                });
                return kept && !dropped;
            })
            .collect();
    }

    fn route_name(&self, resource: &str, action: &str) -> Text {
        let mut name = Text::Known(resource.to_owned());
        match &self.names {
            Names::Default => {}
            Names::All(all) => name = all.clone(),
            Names::Each(each) => {
                if let Some((_, named)) = each
                    .iter()
                    .rev()
                    .find(|(named, _)| return named.known() == Some(action))
                {
                    return named.clone();
                }
                if each.iter().any(|(named, _)| return named.known().is_none()) {
                    return Text::Unknown;
                }
            }
            Names::Unknown => return Text::Unknown,
        }
        let prefix = match &self.prefix {
            Some(Text::Known(prefix)) => format!("{prefix}{DOT}"),
            Some(Text::Unknown) => return Text::Unknown,
            None => String::new(),
        };
        return name.known().map_or(Text::Unknown, |name| {
            return Text::Known(
                format!("{prefix}{name}{DOT}{action}")
                    .trim_matches(DOT)
                    .to_owned(),
            );
        });
    }

    fn defined(&self, name: &str, action: &'static str) -> Defined {
        let shallow = if self.shallow {
            name.rsplit(DOT).next().unwrap_or(name)
        } else {
            name
        };
        let base = wildcard(name.rsplit(DOT).next().unwrap_or(name));
        let (resource, uri, methods): (&str, String, &[&str]) = match (self.kind, action) {
            (Kind::Resource, "index") | (Kind::Singleton, "show") => {
                (name, resource_uri(name), &[GET])
            }
            (Kind::Resource | Kind::Singleton, "create") => {
                (name, format!("{}/{CREATE}", resource_uri(name)), &[GET])
            }
            (Kind::Resource | Kind::Singleton, "store") => (name, resource_uri(name), &[POST]),
            (Kind::Resource, "show") => {
                (shallow, format!("{}/{base}", resource_uri(shallow)), &[GET])
            }
            (Kind::Resource, "edit") => (
                shallow,
                format!("{}/{base}/{EDIT}", resource_uri(shallow)),
                &[GET],
            ),
            (Kind::Resource, "update") => (
                shallow,
                format!("{}/{base}", resource_uri(shallow)),
                &[PUT, PATCH],
            ),
            (Kind::Resource, _) => (
                shallow,
                format!("{}/{base}", resource_uri(shallow)),
                &[DELETE],
            ),
            (Kind::Singleton, "edit") => {
                (shallow, format!("{}/{EDIT}", resource_uri(shallow)), &[GET])
            }
            (Kind::Singleton, "update") => (shallow, resource_uri(shallow), &[PUT, PATCH]),
            (Kind::Singleton, _) => (shallow, resource_uri(shallow), &[DELETE]),
        };
        let handler = match &self.controller {
            Text::Known(controller) => {
                Handler::Text(Text::Known(format!("{controller}{CALLBACK}{action}")))
            }
            Text::Unknown => Handler::Unknown,
        };
        return Defined {
            methods: methods
                .iter()
                .map(|method| return (*method).to_owned())
                .collect(),
            uri: Text::Known(uri),
            handler,
            attributes: Group {
                name: Some(self.route_name(resource, action)),
                middleware: self.middleware.clone(),
                excluded: self.excluded.clone(),
                ..Group::default()
            },
            names: Vec::new(),
            prefixes: Vec::new(),
        };
    }

    fn routes(&self) -> Option<(Option<Group>, Vec<Defined>)> {
        let name = self.name.known()?;
        let (group, name) = match name.rsplit_once(SLASH) {
            Some((prefix, last)) => (
                Some(Group {
                    prefix: Some(Text::Known(prefix.to_owned())),
                    ..Group::default()
                }),
                last,
            ),
            None => (None, name),
        };
        let routes = self
            .actions()
            .into_iter()
            .map(|action| return self.defined(name, action))
            .collect();
        return Some((group, routes));
    }
}

impl Building<'_> {
    fn class_exists(&self, class: &str) -> bool {
        return self
            .metadata
            .get_class_like(class.trim_start_matches(NAMESPACE).as_bytes())
            .is_some();
    }

    fn action(&self, handler: &Handler, group: &Group) -> Option<Action> {
        let text = match handler {
            Handler::Pair { class, method } => {
                return Some(Action {
                    class: class.trim_start_matches(NAMESPACE).to_owned(),
                    method: method.known()?.to_owned(),
                });
            }
            Handler::Text(text) => text.known()?.to_owned(),
            Handler::Closure | Handler::Unknown => return None,
        };
        let controlled = match &group.controller {
            Some(controller) if !self.class_exists(&text) && !text.contains(CALLBACK) => {
                format!("{}{CALLBACK}{text}", controller.known()?)
            }
            Some(_) | None => text,
        };
        let spaced = match &group.namespace {
            Some(namespace) => {
                let namespace = namespace.known()?;
                if controlled.starts_with(NAMESPACE) || controlled.starts_with(namespace) {
                    controlled
                } else {
                    format!("{namespace}{NAMESPACE}{controlled}")
                }
            }
            None => controlled,
        };
        let (class, method) = spaced.split_once(CALLBACK).unwrap_or((&spaced, INVOKE));
        return Some(Action {
            class: class.trim_start_matches(NAMESPACE).to_owned(),
            method: method.to_owned(),
        });
    }

    fn resolved<'t>(&self, listed: impl Iterator<Item = &'t Text>) -> Vec<String> {
        return listed
            .filter_map(Text::known)
            .flat_map(|name| return self.names.resolve(name))
            .collect();
    }

    fn middleware(&self, group: &Group, attributes: &Group) -> Vec<Middleware> {
        let excluded: BTreeSet<String> = self
            .resolved(group.excluded.iter().chain(&attributes.excluded))
            .iter()
            .map(|listed| {
                let class = listed
                    .split_once(PARAMETERS)
                    .map_or(listed.as_str(), |(class, _)| return class);
                return class.trim_start_matches(NAMESPACE).to_ascii_lowercase();
            })
            .collect();
        let resolved = self.resolved(group.middleware.iter().chain(&attributes.middleware));
        let mut middleware: Vec<Middleware> = resolved
            .iter()
            .filter_map(|listed| {
                let (class, parameters) = listed.split_once(PARAMETERS).unwrap_or((listed, ""));
                let class = class.trim_start_matches(NAMESPACE);
                if !self.class_exists(class) || excluded.contains(&class.to_ascii_lowercase()) {
                    return None;
                }
                return Some(Middleware {
                    class: class.to_owned(),
                    parameters: if parameters.is_empty() {
                        Vec::new()
                    } else {
                        parameters.split(',').map(str::to_owned).collect()
                    },
                });
            })
            .collect();
        middleware.dedup();
        return middleware;
    }

    fn declared(&self, group: &Group, defined: &Defined, precedence: Precedence) -> Declared {
        let route_uri = match (&group.prefix, &defined.uri) {
            (Some(Text::Unknown), _) | (_, Text::Unknown) => None,
            (prefix, Text::Known(uri)) => Some(router_prefix(
                prefix.as_ref().and_then(Text::known).unwrap_or_default(),
                uri,
            )),
        };
        let uri = defined
            .attributes
            .prefix
            .iter()
            .chain(&defined.prefixes)
            .try_fold(route_uri, |uri, prefix| {
                return Some(uri.and_then(|uri| return Some(route_prefix(prefix.known()?, &uri))));
            })
            .flatten();
        let mut name = named_after(group.name.as_ref(), defined.attributes.name.as_ref());
        for chained in &defined.names {
            name = named_after(name.as_ref(), Some(chained));
        }
        let mut methods = defined.methods.clone();
        if methods.iter().any(|method| return method == GET)
            && !methods.iter().any(|method| return method == HEAD)
        {
            methods.push(HEAD.to_owned());
        }
        let domain = defined
            .attributes
            .domain
            .as_ref()
            .or(group.domain.as_ref())
            .map(|domain| return domain.known().unwrap_or(UNKNOWN).to_owned());
        return Declared {
            route: Route {
                methods,
                uri: uri.unwrap_or_else(|| return UNKNOWN.to_owned()),
                name: name.and_then(|name| return name.known().map(str::to_owned)),
                domain,
            },
            action: self.action(&defined.handler, group),
            middleware: self.middleware(group, &defined.attributes),
            precedence: Some(precedence),
        };
    }

    fn line_contexts(&self, includer: &Path, line: u32, file: &Path) -> Vec<Vec<Group>> {
        let Some(source) = self.by_path.get(includer) else {
            return vec![Vec::new()];
        };
        let lines = Lines::of(source.file.contents.as_ref());
        let at_line: Vec<&Context> = source
            .record
            .hooks
            .routes()
            .contexts
            .iter()
            .filter(|context| return lines.line(context.offset) == line)
            .collect();
        let name = file.file_name().map(|name| return name.to_string_lossy());
        let hinted: Vec<&Context> = at_line
            .iter()
            .copied()
            .filter(|context| {
                return context.file.is_some() && context.file.as_deref() == name.as_deref();
            })
            .collect();
        let chosen = if hinted.is_empty() { at_line } else { hinted };
        let mut found: Vec<Vec<Group>> = Vec::new();
        for context in chosen {
            if !found.contains(&context.groups) {
                found.push(context.groups.clone());
            }
        }
        return if found.is_empty() {
            vec![Vec::new()]
        } else {
            found
        };
    }

    fn contexts_of(&mut self, file: &Path, depth: usize) -> Vec<Vec<Group>> {
        if let Some(known) = self.contexts.get(file) {
            return known.clone();
        }
        let loaders = self.loaders.get(file).cloned().unwrap_or_default();
        if loaders.is_empty() {
            return vec![Vec::new()];
        }
        if depth >= DEPTH {
            return Vec::new();
        }
        let mut contexts: Vec<Vec<Group>> = Vec::new();
        for loaded in loaders {
            for outer in self.contexts_of(&loaded.includer, depth.saturating_add(1)) {
                for inner in self.line_contexts(&loaded.includer, loaded.line, file) {
                    let mut context = outer.clone();
                    context.extend(inner);
                    if !contexts.contains(&context) {
                        contexts.push(context);
                    }
                }
            }
        }
        self.contexts.insert(file.to_path_buf(), contexts.clone());
        return contexts;
    }

    fn registers(&self, path: &Path, registered: &Registered) -> bool {
        return registered.class.as_ref().map_or_else(
            || {
                return !self
                    .project
                    .scope()
                    .iter()
                    .any(|directory| return path.starts_with(directory));
            },
            |class| {
                return self
                    .metadata
                    .is_instance_of(class.as_bytes(), SERVICE_PROVIDER.as_bytes());
            },
        );
    }
}

pub(crate) fn table(project: &Project, index: &Index) -> Result<RouteTable, IndexError> {
    let Some(path) = project.routes() else {
        return Ok(RouteTable::build(
            &Routes::declared(declared(project, index)),
            project,
            index,
        ));
    };
    let listed = project.read(path).map_err(|error| {
        return IndexError::Read {
            path: path.to_path_buf(),
            error,
        };
    })?;
    return Routes::parse(&listed)
        .and_then(|routes| return RouteTable::new(&routes, project, index))
        .map_err(|error| {
            return IndexError::Routes {
                path: path.to_path_buf(),
                error: Box::new(error),
            };
        });
}

fn declared(project: &Project, index: &Index) -> Vec<Declared> {
    let root = index.root();
    let mut loaders: BTreeMap<&Path, Vec<&Loaded>> = BTreeMap::new();
    for loaded in &index.followed.loaded {
        for file in &loaded.files {
            loaders.entry(file.as_path()).or_default().push(loaded);
        }
    }
    let mut building = Building {
        names: middleware_names(index),
        project,
        metadata: &index.metadata,
        by_path: index
            .sources
            .iter()
            .map(|source| return (root.join(&source.path), source))
            .collect(),
        loaders,
        contexts: BTreeMap::new(),
    };
    let mut declared = Vec::new();
    for (file, source) in index.sources.iter().enumerate() {
        let registered = &source.record.hooks.routes().registered;
        if registered.is_empty() {
            continue;
        }
        let path = root.join(&source.path);
        let contexts = building.contexts_of(&path, 0);
        let mut positions = vec![0_usize; contexts.len()];
        for registered in registered
            .iter()
            .filter(|registered| return building.registers(&path, registered))
        {
            for ((context_index, context), position) in
                contexts.iter().enumerate().zip(&mut positions)
            {
                let mut groups = context.clone();
                groups.extend(registered.groups.iter().cloned());
                let (extra, routes) = match &registered.registration {
                    Registration::Route(defined) => (None, vec![defined.clone()]),
                    Registration::Resource(resource) => match resource.routes() {
                        Some(expanded) => expanded,
                        None => continue,
                    },
                };
                groups.extend(extra);
                let group = groups
                    .iter()
                    .fold(Group::default(), |old, new| return new.within(&old));
                for defined in &routes {
                    declared.push(building.declared(
                        &group,
                        defined,
                        Precedence {
                            group: (file, context_index),
                            position: *position,
                        },
                    ));
                    *position = position.saturating_add(1);
                }
            }
        }
    }
    return declared;
}
