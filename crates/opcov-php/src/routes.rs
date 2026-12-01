use std::collections::BTreeMap;
use std::fmt;

use mago_codex::metadata::CodebaseMetadata;
use serde::{Deserialize, Serialize};

use crate::hierarchy::Hierarchy;
use crate::index::Index;
use crate::laravel::bound_parameter;
use crate::project::Project;
use crate::target::{Kind, Target};

const CLOSURE: &str = "Closure";
const INVOKE: &str = "__invoke";
const HANDLE: &str = "handle";
const CONSTRUCT: &str = "__construct";
const TERMINATE: &str = "terminate";
const AUTHORIZE: &str = "Illuminate\\Auth\\Middleware\\Authorize";
const CLASS_SEPARATOR: char = '\\';

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub struct Route {
    pub methods: Vec<String>,
    pub uri: String,
    pub name: Option<String>,
    pub domain: Option<String>,
}

impl fmt::Display for Route {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(formatter, "{} {}", self.methods.join("|"), self.uri);
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(tag = "as", rename_all = "snake_case")]
pub enum Runs {
    Action,
    Controller,
    Middleware { parameters: Vec<String> },
    Ability { ability: String },
}

impl fmt::Display for Runs {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Action => write!(formatter, "action"),
            Self::Controller => write!(formatter, "controller constructor"),
            Self::Middleware { parameters } if parameters.is_empty() => {
                write!(formatter, "middleware")
            }
            Self::Middleware { parameters } => {
                write!(formatter, "middleware with {}", parameters.join(","))
            }
            Self::Ability { ability } => write!(formatter, "ability {ability}"),
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub struct RouteEntry {
    #[serde(flatten)]
    pub route: Route,
    #[serde(flatten)]
    pub runs: Runs,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub(crate) struct BrokenRoute {
    pub(crate) route: Route,
    #[serde(flatten)]
    pub(crate) runs: Runs,
    pub(crate) method: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Action {
    pub(crate) class: String,
    pub(crate) method: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Middleware {
    pub(crate) class: String,
    pub(crate) parameters: Vec<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Declared {
    pub(crate) route: Route,
    pub(crate) action: Option<Action>,
    pub(crate) middleware: Vec<Middleware>,
    pub(crate) precedence: Option<Precedence>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Precedence {
    pub(crate) group: (usize, usize),
    pub(crate) position: usize,
}

#[derive(Debug, Default, Clone)]
pub struct Routes(Vec<Declared>);

#[derive(Debug, Deserialize)]
struct Listed {
    domain: Option<String>,
    method: String,
    uri: String,
    name: Option<String>,
    action: String,
    middleware: Vec<String>,
}

#[derive(Debug)]
pub enum RoutesError {
    Json(serde_json::Error),
    NoClass { route: Route, middleware: String },
}

impl fmt::Display for RoutesError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Json(error) => write!(
                formatter,
                "the routes are not the JSON array `php artisan route:list --json` writes: {error}"
            ),
            Self::NoClass { route, middleware } => write!(
                formatter,
                "the route {route} runs the middleware {middleware:?}, which names no class: `php artisan route:list` leaves a middleware group unexpanded unless it is given `-vv`, and an alias the application does not define stays a bare name"
            ),
        };
    }
}

impl std::error::Error for RoutesError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        return match self {
            Self::Json(error) => Some(error),
            Self::NoClass { .. } => None,
        };
    }
}

fn class_name(listed: &str) -> String {
    return listed.trim_start_matches('\\').to_owned();
}

fn action(listed: &str) -> Option<Action> {
    if listed == CLOSURE {
        return None;
    }
    let (class, method) = listed.split_once('@').unwrap_or((listed, INVOKE));
    return Some(Action {
        class: class_name(class),
        method: method.to_owned(),
    });
}

fn middleware(listed: &str) -> Option<Middleware> {
    if listed == CLOSURE {
        return None;
    }
    let Some((class, parameters)) = listed.split_once(':') else {
        return Some(Middleware {
            class: class_name(listed),
            parameters: Vec::new(),
        });
    };
    return Some(Middleware {
        class: class_name(class),
        parameters: parameters.split(',').map(str::to_owned).collect(),
    });
}

impl Routes {
    pub(crate) const fn declared(declared: Vec<Declared>) -> Self {
        return Self(declared);
    }

    pub fn parse(json: &[u8]) -> Result<Self, RoutesError> {
        let listed: Vec<Listed> = serde_json::from_slice(json).map_err(RoutesError::Json)?;
        let declared = listed
            .into_iter()
            .map(|listed| {
                return Declared {
                    route: Route {
                        methods: listed.method.split('|').map(str::to_owned).collect(),
                        uri: listed.uri,
                        name: listed.name,
                        domain: listed.domain,
                    },
                    action: action(&listed.action),
                    middleware: listed
                        .middleware
                        .iter()
                        .filter_map(|listed| return middleware(listed))
                        .collect(),
                    precedence: None,
                };
            })
            .collect();
        return Ok(Self(declared));
    }
}

fn declaring(metadata: &CodebaseMetadata, class: &str, method: &str) -> Option<String> {
    return metadata
        .get_declaring_method_class(class.as_bytes(), method.as_bytes())
        .map(|declaring| return declaring.to_string());
}

pub(crate) fn middleware_handler(
    metadata: &CodebaseMetadata,
    class: &str,
) -> Option<(String, &'static str)> {
    return [HANDLE, INVOKE].into_iter().find_map(|method| {
        return declaring(metadata, class, method).map(|declaring| return (declaring, method));
    });
}

pub(crate) fn middleware_lifecycle(
    metadata: &CodebaseMetadata,
    class: &str,
) -> Vec<(String, &'static str)> {
    return [CONSTRUCT, TERMINATE]
        .into_iter()
        .filter_map(|method| {
            return declaring(metadata, class, method).map(|declaring| return (declaring, method));
        })
        .collect();
}

#[derive(Debug, Default, Clone)]
pub struct RouteTable {
    by_method: BTreeMap<(String, String), Vec<RouteEntry>>,
    broken: Vec<BrokenRoute>,
    declared: Vec<Declared>,
    names: BTreeMap<String, Vec<usize>>,
}

struct Builder<'a> {
    project: &'a Project,
    index: &'a Index,
    table: RouteTable,
}

impl Builder<'_> {
    fn indexed(&self, class: &str) -> bool {
        return self
            .index
            .metadata
            .get_class_like(class.as_bytes())
            .is_some();
    }

    fn enter(&mut self, declaring: &str, method: &str, route: &Route, runs: &Runs) {
        self.table
            .by_method
            .entry((declaring.to_ascii_lowercase(), method.to_ascii_lowercase()))
            .or_default()
            .push(RouteEntry {
                route: route.clone(),
                runs: runs.clone(),
            });
    }

    fn enter_if_declared(&mut self, class: &str, method: &str, route: &Route, runs: &Runs) {
        if let Some(declaring) = declaring(&self.index.metadata, class, method) {
            self.enter(&declaring, method, route, runs);
        }
    }

    fn broken(&mut self, class: &str, method: &str, route: &Route, runs: &Runs) {
        if !self.indexed(class) && !self.project.places_in_sources(class) {
            return;
        }
        self.table.broken.push(BrokenRoute {
            route: route.clone(),
            runs: runs.clone(),
            method: format!("{class}@{method}"),
        });
    }

    fn action(&mut self, route: &Route, action: &Action) {
        match declaring(&self.index.metadata, &action.class, &action.method) {
            Some(declaring) => self.enter(&declaring, &action.method, route, &Runs::Action),
            None => self.broken(&action.class, &action.method, route, &Runs::Action),
        }
        self.enter_if_declared(&action.class, CONSTRUCT, route, &Runs::Controller);
    }

    fn known(&self, route: &Route, middleware: &Middleware) -> Result<(), RoutesError> {
        let class = middleware.class.as_str();
        let known = self.indexed(class)
            || self.project.places_in_sources(class)
            || self.project.class_file(class).is_some();
        if !known {
            return Err(RoutesError::NoClass {
                route: route.clone(),
                middleware: class.to_owned(),
            });
        }
        return Ok(());
    }

    fn middleware(&mut self, route: &Route, middleware: &Middleware) {
        let class = middleware.class.as_str();
        let runs = Runs::Middleware {
            parameters: middleware.parameters.clone(),
        };
        let metadata = &self.index.metadata;
        let handler = middleware_handler(metadata, class);
        let lifecycle = middleware_lifecycle(metadata, class);
        match handler {
            Some((declaring, method)) => self.enter(&declaring, method, route, &runs),
            None => self.broken(class, HANDLE, route, &runs),
        }
        for (declaring, method) in lifecycle {
            self.enter(&declaring, method, route, &runs);
        }
    }
}

impl Builder<'_> {
    fn bound_model(&self, action: Option<&Action>, model: &str) -> Option<String> {
        let model = model.trim();
        if model.contains(CLASS_SEPARATOR) {
            return Some(model.trim_start_matches(CLASS_SEPARATOR).to_owned());
        }
        let action = action?;
        return bound_parameter(&self.index.metadata, &action.class, &action.method, model);
    }

    fn abilities(&mut self, route: &Route, action: Option<&Action>, middleware: &Middleware) {
        if !middleware.class.eq_ignore_ascii_case(AUTHORIZE) {
            return;
        }
        let Some((ability, models)) = middleware.parameters.split_first() else {
            return;
        };
        let subject = models
            .first()
            .and_then(|model| return self.bound_model(action, model));
        let runs = Runs::Ability {
            ability: ability.clone(),
        };
        let reached = self.index.hooks.gate().checked(
            Hierarchy(&self.index.metadata),
            ability,
            subject.as_deref(),
        );
        for (class, method) in reached {
            self.enter_if_declared(&class, &method, route, &runs);
        }
    }
}

impl RouteTable {
    pub fn new(routes: &Routes, project: &Project, index: &Index) -> Result<Self, RoutesError> {
        return crate::parallel::analysed(|| return Self::checked(routes, project, index));
    }

    fn checked(routes: &Routes, project: &Project, index: &Index) -> Result<Self, RoutesError> {
        let checker = Builder {
            project,
            index,
            table: Self::default(),
        };
        for declared in &routes.0 {
            for middleware in &declared.middleware {
                checker.known(&declared.route, middleware)?;
            }
        }
        return Ok(Self::build(routes, project, index));
    }

    pub(crate) fn build(routes: &Routes, project: &Project, index: &Index) -> Self {
        let mut builder = Builder {
            project,
            index,
            table: Self::default(),
        };
        for declared in &routes.0 {
            if let Some(action) = &declared.action {
                builder.action(&declared.route, action);
            }
            for middleware in &declared.middleware {
                builder.middleware(&declared.route, middleware);
                builder.abilities(&declared.route, declared.action.as_ref(), middleware);
            }
        }
        let mut table = builder.table;
        for entries in table.by_method.values_mut() {
            entries.sort();
            entries.dedup();
        }
        table.broken.sort();
        table.broken.dedup();
        for (position, declared) in routes.0.iter().enumerate() {
            if let Some(name) = &declared.route.name {
                table.names.entry(name.clone()).or_default().push(position);
            }
        }
        table.declared.clone_from(&routes.0);
        return table;
    }

    pub(crate) fn declared(&self) -> &[Declared] {
        return &self.declared;
    }

    pub(crate) fn named(&self, name: &str) -> impl Iterator<Item = &Declared> {
        let declared = self.declared();
        return self
            .names
            .get(name)
            .into_iter()
            .flatten()
            .filter_map(move |position| return declared.get(*position));
    }

    #[must_use]
    pub fn entering(&self, target: &Target) -> &[RouteEntry] {
        let (Kind::Method, Some(class)) = (target.kind, target.class.as_deref()) else {
            return &[];
        };
        return self
            .by_method
            .get(&(
                class.to_ascii_lowercase(),
                target.member.to_ascii_lowercase(),
            ))
            .map_or(&[], Vec::as_slice);
    }

    pub(crate) fn broken(&self) -> &[BrokenRoute] {
        return &self.broken;
    }
}
