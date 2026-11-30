use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::visibility::Visibility;
use mago_database::file::FileId;
use mago_names::resolver::NameResolver;
use mago_syntax::cst::{Call, Expression, Statement};
use mago_syntax::parser::parse_file;
use serde::Serialize;

use super::middleware::GlobalMiddleware;
use crate::hierarchy::Hierarchy;
use crate::index::Index;
use crate::routes::{RouteEntry, RouteTable};
use crate::target::{Kind, Resolution, Target};
use crate::triggers::{Cause, Event, Framework, Side};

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
const PEST_FUNCTIONS: &str = "vendor/pestphp/pest/src/Functions.php";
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

pub(super) fn is_pest_file(index: &Index, path: &str) -> bool {
    let declared_by_pest = |name: &str| {
        return index
            .metadata
            .get_function(name.as_bytes())
            .is_some_and(|function| {
                return function.span.file_id == FileId::new(PEST_FUNCTIONS.as_bytes());
            });
    };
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

pub(super) fn of_member(
    index: &Index,
    routes: &RouteTable,
    global: &GlobalMiddleware,
    target: &Target,
) -> Vec<EntryPoint> {
    let (Kind::Method, Some(class)) = (target.kind, target.class.as_deref()) else {
        return Vec::new();
    };
    let method = target.member.as_str();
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
    let triggers =
        Framework::new(&index.metadata, &index.hooks, &index.listeners).triggers(class, method);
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
            Cause::Listener(_) | Cause::Scope => {}
        }
    }
    for resolution in [Resolution::Typed, Resolution::ByName] {
        let heard: Vec<&Event> = triggers
            .iter()
            .filter(|trigger| return trigger.resolution == resolution)
            .filter_map(|trigger| {
                return match &trigger.cause {
                    Cause::Listener(event) => Some(event),
                    Cause::Job | Cause::Command(_) | Cause::ModelHook(_) | Cause::Scope => None,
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
    let classes = test_classes(&index.metadata, class, method);
    if !classes.is_empty() {
        entries.push(EntryPoint::PhpunitTest { classes });
    }
    entries.sort();
    entries.dedup();
    return entries;
}
