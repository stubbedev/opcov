use std::collections::{BTreeMap, BTreeSet, HashMap};

use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_syntax::cst::{ClassLikeMemberSelector, Expression, Program, StaticMethodCall};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use super::Registrations;
use super::descendants;
use super::evaluate::{Evaluator, Found, Frame};
use super::values::{Key, Possible, Value};
use crate::analysis::Context;
use crate::index::Source;
use crate::syntax::{argument_value, class_or_string, string_literal};

const MCP_FACADE: &str = "Laravel\\Mcp\\Facades\\Mcp";
const MCP_SERVER: &str = "Laravel\\Mcp\\Server";
const PRIMITIVES: [&str; 3] = ["tools", "resources", "prompts"];
const BOOTING: [&str; 2] = ["__construct", "boot"];
const DATA_CASTS: &str = "data.casts";
const DATA_TRANSFORMERS: &str = "data.transformers";

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum Transport {
    Web,
    Local,
}

impl Transport {
    const fn named(method: &str) -> Option<Self> {
        if method.eq_ignore_ascii_case("web") {
            return Some(Self::Web);
        }
        if method.eq_ignore_ascii_case("local") {
            return Some(Self::Local);
        }
        return None;
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Served {
    pub(crate) transport: Transport,
    pub(crate) handle: Option<String>,
    pub(crate) server: Option<String>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct McpRegistrations {
    served: BTreeSet<Served>,
}

impl McpRegistrations {
    pub(crate) fn extend(&mut self, other: Self) {
        self.served.extend(other.served);
    }
}

struct Collector<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> McpRegistrations {
    let mut found = McpRegistrations::default();
    Collector { names }.walk_program(program, &mut found);
    return found;
}

impl<'ast, 'arena> Walker<'ast, 'arena, McpRegistrations> for Collector<'_, 'arena> {
    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        found: &mut McpRegistrations,
    ) {
        let Expression::Identifier(class) = call.class.unparenthesized() else {
            return;
        };
        if !String::from_utf8_lossy(self.names.get(class)).eq_ignore_ascii_case(MCP_FACADE) {
            return;
        }
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let Some(transport) = Transport::named(&String::from_utf8_lossy(method.value)) else {
            return;
        };
        let mut arguments = call.argument_list.arguments.iter().map(argument_value);
        let handle = arguments
            .next()
            .and_then(|handle| return string_literal(handle.unparenthesized()));
        let server = arguments
            .next()
            .and_then(|server| return class_or_string(self.names, server.unparenthesized()));
        found.served.insert(Served {
            transport,
            handle,
            server,
        });
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Primitives {
    pub(crate) classes: Vec<String>,
    pub(crate) open: bool,
}

impl Primitives {
    fn add(&mut self, possible: &Possible) {
        for value in possible.iter() {
            match value {
                Value::Text(class) | Value::Object(class) => self.classes.push(class.clone()),
                Value::Array(entries) => {
                    for (_, element) in entries {
                        self.add(element);
                    }
                }
                Value::Null => {}
                _ => self.open = true,
            }
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Mapping {
    pub(crate) from: Option<String>,
    pub(crate) to: String,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Packages {
    served: Vec<Served>,
    listed: BTreeMap<String, Primitives>,
    casts: Vec<Mapping>,
    transformers: Vec<Mapping>,
}

fn mappings(possible: &Possible) -> Vec<Mapping> {
    let mut found = Vec::new();
    for entries in possible.arrays() {
        for (key, value) in entries {
            let from = match key {
                Key::Text(from) => Some(from.clone()),
                Key::Int(_) | Key::Unknown => None,
            };
            for to in value.iter() {
                if let Value::Text(to) = to {
                    found.push(Mapping {
                        from: from.clone(),
                        to: to.clone(),
                    });
                }
            }
        }
    }
    return found;
}

impl Packages {
    pub(crate) fn collect(
        context: &Context<'_>,
        sources: &[Source],
        registrations: &Registrations,
    ) -> Self {
        let mut registered: BTreeSet<Served> = BTreeSet::new();
        for source in sources {
            registered.extend(source.record.hooks.mcp().served.iter().cloned());
        }
        let files: HashMap<FileId, &File> = sources
            .iter()
            .map(|source| return (source.file.file_id(), &source.file))
            .collect();
        let evaluator = Evaluator::new(context, &files);
        let mut listed = BTreeMap::new();
        for server in descendants(context.metadata, MCP_SERVER.as_bytes()) {
            let server = server.to_string();
            let mut primitives = Primitives::default();
            for property in PRIMITIVES {
                if let Some(default) = evaluator.property(&server, property) {
                    primitives.add(&default);
                }
            }
            for method in BOOTING {
                evaluator.call(&server, method, Frame::of(Some(&server)));
            }
            for found in evaluator.take() {
                if let Found::Property {
                    property, value, ..
                } = found
                    && PRIMITIVES.contains(&property.as_str())
                {
                    primitives.add(&value);
                }
            }
            primitives.classes.sort();
            primitives.classes.dedup();
            listed.insert(server, primitives);
        }
        return Self {
            served: registered.into_iter().collect(),
            listed,
            casts: mappings(&registrations.configured(DATA_CASTS)),
            transformers: mappings(&registrations.configured(DATA_TRANSFORMERS)),
        };
    }

    pub(crate) fn served(&self) -> &[Served] {
        return &self.served;
    }

    pub(crate) fn listed(&self) -> impl Iterator<Item = (&str, &Primitives)> {
        return self
            .listed
            .iter()
            .map(|(server, listed)| return (server.as_str(), listed));
    }

    pub(crate) fn casts(&self) -> &[Mapping] {
        return &self.casts;
    }

    pub(crate) fn transformers(&self) -> &[Mapping] {
        return &self.transformers;
    }
}
