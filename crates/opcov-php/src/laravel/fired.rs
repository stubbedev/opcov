use std::collections::BTreeSet;

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    ArgumentList, ArrayElement, Class, ClassLikeMemberSelector, Expression, LocalIdentifier,
    Method, MethodCall, Program, Trait,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::syntax::{argument_value, class_or_string, is_this};
use crate::target::{Resolution, Unknown};

const FIRE_MODEL_EVENT: &[u8] = b"fireModelEvent";
const FIRE_CUSTOM_MODEL_EVENT: &[u8] = b"fireCustomModelEvent";
const ADD_OBSERVABLE_EVENTS: &[u8] = b"addObservableEvents";
const CONSTRUCTOR: &str = "__construct";
const INITIALIZER: &str = "initialize";

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Dispatches {
    Everything,
    CustomClass,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Named {
    Literal(String),
    Unknown,
}

impl Named {
    fn names(&self, event: &str) -> Option<Resolution> {
        return match self {
            Self::Literal(named) => (named == event).then_some(Resolution::Typed),
            Self::Unknown => Some(Resolution::Unresolved(Unknown::Name)),
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct Firing {
    class: String,
    method: String,
    event: Named,
    dispatches: Dispatches,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct Observable {
    class: String,
    event: Named,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Fired {
    firings: BTreeSet<Firing>,
    observables: BTreeSet<Observable>,
}

impl Fired {
    pub(crate) fn extend(&mut self, other: Self) {
        self.firings.extend(other.firings);
        self.observables.extend(other.observables);
    }

    pub(crate) fn firing(
        &self,
        holds: impl Fn(&str) -> bool,
        event: &str,
        reached: Dispatches,
    ) -> Vec<(String, Resolution)> {
        let mut found: Vec<(String, Resolution)> = Vec::new();
        for firing in &self.firings {
            if reached == Dispatches::Everything && firing.dispatches == Dispatches::CustomClass {
                continue;
            }
            let Some(resolution) = firing.event.names(event) else {
                continue;
            };
            if !holds(&firing.class) {
                continue;
            }
            match found
                .iter_mut()
                .find(|(method, _)| return method.eq_ignore_ascii_case(&firing.method))
            {
                Some((_, kept)) => *kept = (*kept).min(resolution),
                None => found.push((firing.method.clone(), resolution)),
            }
        }
        return found;
    }

    pub(crate) fn observable(
        &self,
        holds: impl Fn(&str) -> bool,
        event: &str,
    ) -> Option<Resolution> {
        return self
            .observables
            .iter()
            .filter(|observable| return holds(&observable.class))
            .filter_map(|observable| return observable.event.names(event))
            .min();
    }
}

#[derive(Default)]
struct Collecting {
    fired: Fired,
    classes: Vec<String>,
    method: Option<String>,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Fired {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.fired;
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

impl Collector<'_, '_> {
    fn enter(&self, name: &LocalIdentifier<'_>, collecting: &mut Collecting) {
        collecting
            .classes
            .push(text(self.names.resolve(name).unwrap_or(name.value)));
    }

    fn named(&self, expression: Option<&Expression<'_>>) -> Named {
        return expression
            .and_then(|expression| return class_or_string(self.names, expression))
            .map_or(Named::Unknown, Named::Literal);
    }

    fn observed(&self, arguments: &ArgumentList<'_>) -> Vec<Named> {
        let values: Vec<&Expression<'_>> = arguments.arguments.iter().map(argument_value).collect();
        let elements = match values.first().map(|first| return first.unparenthesized()) {
            Some(Expression::Array(array)) => array.elements.as_slice(),
            Some(Expression::LegacyArray(array)) => array.elements.as_slice(),
            _ => {
                return values
                    .iter()
                    .map(|value| return self.named(Some(value)))
                    .collect();
            }
        };
        return elements
            .iter()
            .map(|element| {
                return match element {
                    ArrayElement::Value(value) => self.named(Some(value.value)),
                    ArrayElement::KeyValue(_)
                    | ArrayElement::Variadic(_)
                    | ArrayElement::Missing(_) => Named::Unknown,
                };
            })
            .collect();
    }
}

fn constructs(method: &str) -> bool {
    return method.eq_ignore_ascii_case(CONSTRUCTOR)
        || method
            .get(..INITIALIZER.len())
            .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(INITIALIZER));
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        self.enter(&class.name, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collecting: &mut Collecting) {
        self.enter(&used.name, collecting);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = Some(text(method.name.value));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = None;
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        let (ClassLikeMemberSelector::Identifier(selector), true, Some(class), Some(method)) = (
            &call.method,
            is_this(call.object.unparenthesized()),
            collecting.classes.last().cloned(),
            collecting.method.clone(),
        ) else {
            return;
        };
        let name = selector.value;
        let first = call.argument_list.arguments.first().map(argument_value);
        let dispatches = if name.eq_ignore_ascii_case(FIRE_MODEL_EVENT) {
            Dispatches::Everything
        } else if name.eq_ignore_ascii_case(FIRE_CUSTOM_MODEL_EVENT) {
            Dispatches::CustomClass
        } else {
            if name.eq_ignore_ascii_case(ADD_OBSERVABLE_EVENTS) && constructs(&method) {
                for event in self.observed(&call.argument_list) {
                    collecting.fired.observables.insert(Observable {
                        class: class.clone(),
                        event,
                    });
                }
            }
            return;
        };
        collecting.fired.firings.insert(Firing {
            class,
            method,
            event: self.named(first),
            dispatches,
        });
    }
}
