use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::visibility::Visibility;
use mago_names::resolver::NameResolver;
use mago_syntax::cst::{Call, Expression, Statement};
use mago_syntax::parser::parse_file;
use serde::Serialize;

use super::middleware::GlobalMiddleware;
use crate::hierarchy::Hierarchy;
use crate::index::Index;
use crate::laravel::testing::declared_by_pest;
use crate::laravel::{
    Certainty, ExceptionHandling as Handling, Loading, Phase, Reach, Reached, Stores, Transport,
};
use crate::routes::{RouteEntry, RouteTable};
use crate::target::{Kind, Resolution, Target};
use crate::triggers::{Cause, Event, Side};

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if passes the field by reference"
)]
fn is_typed(resolution: &Resolution) -> bool {
    return *resolution == Resolution::Typed;
}

const TEST_CASE: &str = "PHPUnit\\Framework\\TestCase";
const TEST_ATTRIBUTE: &str = "PHPUnit\\Framework\\Attributes\\Test";
const TEST_PREFIX: &str = "test";
const PEST_TESTS: [&str; 3] = ["test", "it", "describe"];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub(super) enum EntryPoint {
    Route(RouteEntry),
    Command {
        name: String,
    },
    Job,
    Listener {
        events: Vec<String>,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
    ModelHook {
        model: String,
        instance: Vec<String>,
        query: Vec<String>,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
    PhpunitTest {
        classes: Vec<String>,
    },
    PestTest,
    EveryRequest {
        middleware: String,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
    Provider {
        provider: String,
        phase: Booting,
        #[serde(skip_serializing_if = "Registered::is_always")]
        registered: Registered,
        #[serde(skip_serializing_if = "Load::is_eager")]
        load: Load,
    },
    Macro {
        classes: Vec<String>,
        name: Option<String>,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
    Driver {
        manager: String,
        driver: Option<String>,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
    Configured {
        key: String,
    },
    McpServer {
        transport: Transport,
        handle: Option<String>,
        server: Option<String>,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
    ExceptionHandler {
        handles: Handles,
        exceptions: Vec<String>,
        #[serde(skip_serializing_if = "is_typed")]
        resolution: Resolution,
    },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "snake_case")]
pub(super) enum Booting {
    Register,
    Boot,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "snake_case")]
pub(super) enum Registered {
    Always,
    Conditionally,
}

impl Registered {
    #[expect(
        clippy::trivially_copy_pass_by_ref,
        reason = "serde's skip_serializing_if passes the field by reference"
    )]
    const fn is_always(&self) -> bool {
        return matches!(self, Self::Always);
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "snake_case")]
pub(super) enum Load {
    Eager,
    Deferred {
        services: Option<Vec<String>>,
        #[serde(skip_serializing_if = "Vec::is_empty")]
        events: Vec<String>,
    },
}

impl Load {
    const fn is_eager(&self) -> bool {
        return matches!(self, Self::Eager);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "snake_case")]
pub(super) enum Handles {
    Reported,
    Rendered,
    ReportedAndRendered,
}

fn registered(reached: &[Reached]) -> Vec<EntryPoint> {
    return reached
        .iter()
        .filter_map(|reached| {
            let resolution = reached.resolution;
            return match &reached.reach {
                Reach::Provider {
                    provider,
                    phase,
                    certainty,
                    loading,
                } => Some(EntryPoint::Provider {
                    provider: provider.clone(),
                    phase: match phase {
                        Phase::Register => Booting::Register,
                        Phase::Boot => Booting::Boot,
                    },
                    registered: match certainty {
                        Certainty::Always => Registered::Always,
                        Certainty::Conditional => Registered::Conditionally,
                    },
                    load: match loading {
                        Loading::Eager => Load::Eager,
                        Loading::Deferred { services, events } => Load::Deferred {
                            services: services.clone(),
                            events: events.clone(),
                        },
                    },
                }),
                Reach::Macro { stores, name } => Some(EntryPoint::Macro {
                    classes: match stores {
                        Stores::Known(stores) => stores.clone(),
                        Stores::Any => Vec::new(),
                    },
                    name: name.clone(),
                    resolution,
                }),
                Reach::Driver {
                    driver, selection, ..
                } => Some(EntryPoint::Driver {
                    manager: selection.family.manager.to_owned(),
                    driver: driver.clone(),
                    resolution,
                }),
                Reach::Configured { key, .. } => Some(EntryPoint::Configured { key: key.clone() }),
                Reach::Exception { handling, handled } => Some(EntryPoint::ExceptionHandler {
                    handles: match handling {
                        Handling::Report => Handles::Reported,
                        Handling::Render => Handles::Rendered,
                        Handling::Both => Handles::ReportedAndRendered,
                    },
                    exceptions: handled.clone().unwrap_or_default(),
                    resolution,
                }),
                Reach::Mixed { .. } | Reach::Listens { .. } => None,
            };
        })
        .collect();
}

pub(super) fn of_script(index: &Index, path: &str) -> Vec<EntryPoint> {
    let mut entries = registered(index.registrations.scripted(path));
    if is_pest_file(index, path) {
        entries.push(EntryPoint::PestTest);
    }
    entries.sort();
    entries.dedup();
    return entries;
}

fn original(codebase: &CodebaseMetadata, class: &[u8]) -> Option<String> {
    return codebase
        .get_class_like(class)
        .map(|metadata| return metadata.original_name.to_string());
}

fn test_classes(codebase: &CodebaseMetadata, class: &str, method: &str) -> Vec<String> {
    if !Hierarchy(codebase).is(class, TEST_CASE) {
        return Vec::new();
    }
    let Some(metadata) = codebase.get_method(class.as_bytes(), method.as_bytes()) else {
        return Vec::new();
    };
    let public = metadata
        .method_metadata
        .as_ref()
        .is_some_and(|method| return method.visibility == Visibility::Public);
    let marked = method.starts_with(TEST_PREFIX)
        || metadata.attributes.iter().any(|attribute| {
            return attribute
                .name
                .as_bytes()
                .eq_ignore_ascii_case(TEST_ATTRIBUTE.as_bytes());
        });
    if !public || !marked {
        return Vec::new();
    }
    let descendants = codebase
        .get_class_like(class.as_bytes())
        .and_then(|metadata| return codebase.all_class_like_descendants.get(&metadata.name))
        .into_iter()
        .flatten()
        .map(|descendant| return descendant.as_bytes().to_vec());
    let mut classes: Vec<String> = std::iter::once(class.as_bytes().to_vec())
        .chain(descendants)
        .filter(|candidate| {
            let concrete = codebase
                .get_class_like(candidate)
                .is_some_and(|metadata| return !metadata.flags.is_abstract());
            let runs_this = codebase
                .get_declaring_method_class(candidate, method.as_bytes())
                .is_some_and(|declaring| {
                    return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                });
            return concrete && runs_this;
        })
        .filter_map(|candidate| return original(codebase, &candidate))
        .collect();
    classes.sort();
    classes.dedup();
    return classes;
}

const fn innermost_call<'a>(mut expression: &'a Expression<'a>) -> Option<&'a Expression<'a>> {
    loop {
        match expression {
            Expression::Call(Call::Method(call)) => expression = call.object,
            Expression::Call(Call::NullSafeMethod(call)) => expression = call.object,
            Expression::Call(Call::Function(_)) => return Some(expression),
            _ => return None,
        }
    }
}

fn is_pest_file(index: &Index, path: &str) -> bool {
    let declared_by_pest = |name: &str| return declared_by_pest(&index.metadata, name);
    let Some(source) = index
        .positions
        .get(path)
        .and_then(|position| return index.sources.get(*position))
    else {
        return false;
    };
    let arena = LocalArena::new();
    let program = parse_file(&arena, &source.file);
    let names = NameResolver::new(&arena).resolve(program);
    return program.statements.iter().any(|statement| {
        let Statement::Expression(statement) = statement else {
            return false;
        };
        let Some(Expression::Call(Call::Function(call))) = innermost_call(statement.expression)
        else {
            return false;
        };
        let Expression::Identifier(identifier) = call.function else {
            return false;
        };
        let resolved = String::from_utf8_lossy(names.get(identifier)).into_owned();
        let local = String::from_utf8_lossy(identifier.value()).into_owned();
        return [resolved, local].iter().any(|name| {
            return PEST_TESTS
                .iter()
                .any(|test| return name.eq_ignore_ascii_case(test))
                && declared_by_pest(name);
        });
    });
}

fn mcp_servers(index: &Index, class: &str, method: &str) -> Vec<EntryPoint> {
    let hierarchy = Hierarchy(&index.metadata);
    let mut entries = Vec::new();
    for (server, resolution) in index.framework().mcp_servers(class, method) {
        for served in index.packages.served() {
            let reached = match &served.server {
                Some(named) if hierarchy.exists(named) && hierarchy.is(named, &server) => {
                    resolution
                }
                Some(_) => continue,
                None => Resolution::ByName,
            };
            entries.push(EntryPoint::McpServer {
                transport: served.transport,
                handle: served.handle.clone(),
                server: served.server.clone(),
                resolution: reached,
            });
        }
    }
    return entries;
}

pub(super) fn of_member(
    index: &Index,
    routes: &RouteTable,
    global: &GlobalMiddleware,
    target: &Target,
) -> Vec<EntryPoint> {
    if !matches!(target.kind, Kind::Method | Kind::Function) {
        return Vec::new();
    }
    let mut entries: Vec<EntryPoint> = routes
        .entering(target)
        .iter()
        .cloned()
        .map(EntryPoint::Route)
        .collect();
    entries.extend(
        global
            .entering(target)
            .into_iter()
            .map(|(middleware, resolution)| {
                return EntryPoint::EveryRequest {
                    middleware,
                    resolution,
                };
            }),
    );
    let triggers = index.framework().target_triggers(target);
    for trigger in &triggers {
        match &trigger.cause {
            Cause::Job => entries.push(EntryPoint::Job),
            Cause::Command(name) => entries.push(EntryPoint::Command { name: name.clone() }),
            Cause::ModelHook(model) => entries.push(EntryPoint::ModelHook {
                model: model.clone(),
                instance: trigger.members(Side::Instance),
                query: trigger.members(Side::Query),
                resolution: trigger.resolution,
            }),
            Cause::Listener(_)
            | Cause::Scope
            | Cause::Lifecycle
            | Cause::Message
            | Cause::Ability
            | Cause::Implicit
            | Cause::Request => {}
        }
    }
    for resolution in [Resolution::Typed, Resolution::ByName] {
        let heard: Vec<&Event> = triggers
            .iter()
            .filter(|trigger| return trigger.resolution == resolution)
            .filter_map(|trigger| {
                return match &trigger.cause {
                    Cause::Listener(event) => Some(event),
                    Cause::Job
                    | Cause::Command(_)
                    | Cause::ModelHook(_)
                    | Cause::Scope
                    | Cause::Lifecycle
                    | Cause::Message
                    | Cause::Ability
                    | Cause::Implicit
                    | Cause::Request => None,
                };
            })
            .collect();
        let mut events: Vec<String> = heard
            .iter()
            .filter_map(|event| return event.name().map(str::to_owned))
            .collect();
        let unnamed = heard.iter().any(|event| return event.name().is_none());
        if events.is_empty() && !unnamed {
            continue;
        }
        events.sort();
        events.dedup();
        entries.push(EntryPoint::Listener { events, resolution });
    }
    if target.kind == Kind::Function && target.class.is_none() {
        entries.extend(registered(
            index.registrations.reaching_function(&target.member),
        ));
    }
    if let (Kind::Method, Some(class)) = (target.kind, target.class.as_deref()) {
        let method = target.member.as_str();
        entries.extend(mcp_servers(index, class, method));
        entries.extend(registered(index.registrations.reaching(class, method)));
        let classes = test_classes(&index.metadata, class, method);
        if !classes.is_empty() {
            entries.push(EntryPoint::PhpunitTest { classes });
        }
    }
    entries.sort();
    entries.dedup();
    return entries;
}
