mod bodies;
mod built;
mod flow;
mod held;
mod reads;
mod scope;
mod supplied;
mod takers;
mod walks;

use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::sync::Arc;

use mago_codex::metadata::CodebaseMetadata;
use mago_names::ResolvedNames;
use mago_span::Span;
use mago_syntax::cst::Program;
use serde::{Deserialize, Serialize};

pub(crate) use bodies::Bodies;
pub(crate) use built::{
    Built, Filled, Forwarded, Injected, Typing, arity, constructs, required_parameters,
};
pub(crate) use flow::{keeps, narrow};
pub(crate) use held::reassigned;
pub(crate) use reads::{Holder, Read, reads};
pub(crate) use supplied::{Spans, Supplied, within};
pub(crate) use takers::Takers;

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
    constructed: Vec<Constructed>,
    supplied: Spans,
    exact: Arc<Exact>,
}

#[derive(Debug, Clone)]
pub(crate) struct Constructed {
    pub(crate) class: String,
    pub(crate) property: String,
    pub(crate) narrowed: Narrowed,
}

pub(crate) type Unshared = BTreeSet<(String, String)>;

pub(crate) type Exact = BTreeMap<Slot, String>;

#[derive(Debug, Default)]
pub(crate) struct Held(BTreeMap<String, Vec<(String, Narrowed)>>);

impl Held {
    pub(crate) fn hold(&mut self, constructed: Constructed) {
        let held = self
            .0
            .entry(constructed.class.to_ascii_lowercase())
            .or_default();
        if let Some((_, narrowed)) = held
            .iter_mut()
            .find(|(property, _)| return property == &constructed.property)
        {
            narrowed.extend(constructed.narrowed);
            return;
        }
        held.push((constructed.property, constructed.narrowed));
    }

    pub(crate) fn seeds(&self, codebase: &CodebaseMetadata, class: &str) -> &[(String, Narrowed)] {
        let Some(constructor) =
            codebase.get_declaring_method_class(class.as_bytes(), b"__construct")
        else {
            return &[];
        };
        return self
            .0
            .get(&constructor.to_string().to_ascii_lowercase())
            .map_or(&[], Vec::as_slice);
    }
}

impl Narrowing {
    pub(crate) fn receiver(&self, span: Span) -> Option<&[String]> {
        return self
            .receivers
            .get(&(span.start.offset, span.end.offset))
            .map(Vec::as_slice);
    }

    pub(crate) fn supplied(&self, span: Span) -> Option<&[String]> {
        return self
            .supplied
            .get(&(span.start.offset, span.end.offset))
            .map(Vec::as_slice);
    }

    pub(crate) fn supplied_by(mut self, supplied: Option<&Spans>) -> Self {
        if let Some(supplied) = supplied {
            self.supplied.clone_from(supplied);
        }
        return self;
    }

    pub(crate) fn exactly(mut self, exact: &Arc<Exact>) -> Self {
        self.exact = Arc::clone(exact);
        return self;
    }

    pub(crate) fn exact(&self, slot: &Slot) -> Option<&str> {
        return self.exact.get(slot).map(String::as_str);
    }

    pub(crate) fn state(&self, span: Span) -> Option<&Arc<Narrowed>> {
        return self.states.get(&(span.start.offset, span.end.offset));
    }

    pub(crate) fn constructed(self) -> Vec<Constructed> {
        return self.constructed;
    }
}
