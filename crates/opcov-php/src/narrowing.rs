mod bodies;
mod built;
mod flow;

use std::collections::{BTreeMap, HashMap};
use std::sync::Arc;

use mago_codex::metadata::CodebaseMetadata;
use mago_names::ResolvedNames;
use mago_span::Span;
use mago_syntax::cst::Program;
use serde::{Deserialize, Serialize};

pub(crate) use bodies::Bodies;
pub(crate) use built::{Built, Filled, Forwarded, Injected, Typing};
pub(crate) use flow::narrow;

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Objects {
    bodies: Bodies,
    built: Built,
}

impl Objects {
    pub(crate) fn extend(&mut self, other: Self) {
        self.bodies.extend(other.bodies);
        self.built.extend(other.built);
    }

    pub(crate) const fn bodies(&self) -> &Bodies {
        return &self.bodies;
    }

    pub(crate) const fn built(&self) -> &Built {
        return &self.built;
    }
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Objects {
    return Objects {
        bodies: bodies::collect(names, program),
        built: built::collect(names, program),
    };
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) struct Slot {
    class: String,
    name: String,
}

pub(crate) fn slot(codebase: &CodebaseMetadata, class: &str, property: &str) -> Option<Slot> {
    let declaring = codebase
        .get_declaring_property_class(class.as_bytes(), format!("${property}").as_bytes())?;
    return Some(Slot {
        class: declaring.to_string().to_ascii_lowercase(),
        name: property.to_owned(),
    });
}

pub(crate) type Narrowed = BTreeMap<Slot, Vec<String>>;

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Dispatching {
    pub(crate) held: Option<Slot>,
    pub(crate) state: Option<Arc<Narrowed>>,
}

#[derive(Debug, Default)]
pub(crate) struct Narrowing {
    receivers: HashMap<(u32, u32), Vec<String>>,
    states: HashMap<(u32, u32), Arc<Narrowed>>,
}

impl Narrowing {
    pub(crate) fn receiver(&self, span: Span) -> Option<&[String]> {
        return self
            .receivers
            .get(&(span.start.offset, span.end.offset))
            .map(Vec::as_slice);
    }

    pub(crate) fn state(&self, span: Span) -> Option<&Arc<Narrowed>> {
        return self.states.get(&(span.start.offset, span.end.offset));
    }
}
