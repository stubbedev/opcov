use std::collections::BTreeSet;

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    ArgumentList, ArrayElement, Class, ClassLikeMemberSelector, Expression, LocalIdentifier,
    Method, Program, StaticMethodCall, Trait,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use super::hooks::model_event_names;
use crate::hierarchy::Hierarchy;
use crate::syntax::{argument_value, class_constant, string_literal};

const ADD_GLOBAL_SCOPE: &[u8] = b"addGlobalScope";
const ADD_GLOBAL_SCOPES: &[u8] = b"addGlobalScopes";

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Scoped {
    Class(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct GlobalScope {
    holder: String,
    scope: Scoped,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct ExternalEvent {
    owner: String,
    method: String,
    model: String,
    event: String,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct ModelRegistrations {
    global_scopes: BTreeSet<GlobalScope>,
    events: BTreeSet<ExternalEvent>,
}

impl ModelRegistrations {
    pub(crate) fn extend(&mut self, other: Self) {
        self.global_scopes.extend(other.global_scopes);
        self.events.extend(other.events);
    }

    pub(crate) fn holders(&self) -> impl Iterator<Item = &str> {
        return self
            .global_scopes
            .iter()
            .map(|registered| return registered.holder.as_str());
    }

    pub(crate) fn scoped_models(
        &self,
        hierarchy: Hierarchy<'_>,
        scope: &str,
    ) -> Vec<(String, bool)> {
        return self
            .global_scopes
            .iter()
            .filter_map(|registered| {
                return match &registered.scope {
                    Scoped::Class(class) => (hierarchy.exists(class) && hierarchy.is(class, scope))
                        .then(|| return (registered.holder.clone(), true)),
                    Scoped::Unknown => Some((registered.holder.clone(), false)),
                };
            })
            .collect();
    }

    pub(crate) fn registered_events(
        &self,
        owner: &str,
        method: &str,
    ) -> Vec<(String, Vec<String>)> {
        let mut found: Vec<(String, Vec<String>)> = Vec::new();
        for registered in self.events.iter().filter(|registered| {
            return registered.owner.eq_ignore_ascii_case(owner)
                && registered.method.eq_ignore_ascii_case(method);
        }) {
            match found
                .iter_mut()
                .find(|(model, _)| return *model == registered.model)
            {
                Some((_, events)) => events.push(registered.event.clone()),
                None => found.push((registered.model.clone(), vec![registered.event.clone()])),
            }
        }
        return found;
    }
}

#[derive(Default)]
struct Collecting {
    registrations: ModelRegistrations,
    classes: Vec<String>,
    method: Option<String>,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> ModelRegistrations {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.registrations;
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

    fn scope_class(&self, expression: &Expression<'_>) -> Option<Scoped> {
        return match expression.unparenthesized() {
            Expression::Closure(_) | Expression::ArrowFunction(_) => None,
            Expression::Instantiation(instantiation) => Some(match instantiation.class {
                Expression::Identifier(class) => Scoped::Class(text(self.names.get(class))),
                _ => Scoped::Unknown,
            }),
            other => Some(class_constant(self.names, other).map_or(Scoped::Unknown, Scoped::Class)),
        };
    }

    fn scopes_of(&self, arguments: &ArgumentList<'_>, many: bool) -> Vec<Scoped> {
        let values: Vec<&Expression<'_>> = arguments.arguments.iter().map(argument_value).collect();
        if many {
            let Some(first) = values.first() else {
                return Vec::new();
            };
            let elements = match first.unparenthesized() {
                Expression::Array(array) => array.elements.as_slice(),
                Expression::LegacyArray(array) => array.elements.as_slice(),
                _ => return vec![Scoped::Unknown],
            };
            return elements
                .iter()
                .filter_map(|element| {
                    return match element {
                        ArrayElement::KeyValue(pair) => self.scope_class(pair.value),
                        ArrayElement::Value(value) => self.scope_class(value.value),
                        ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {
                            Some(Scoped::Unknown)
                        }
                    };
                })
                .collect();
        }
        return match values.as_slice() {
            [only] => self.scope_class(only).into_iter().collect(),
            [name, implementation, ..] if string_literal(name).is_some() => {
                match implementation.unparenthesized() {
                    Expression::Instantiation(_)
                    | Expression::Closure(_)
                    | Expression::ArrowFunction(_) => {
                        self.scope_class(implementation).into_iter().collect()
                    }
                    _ => vec![Scoped::Unknown],
                }
            }
            [] => Vec::new(),
            _ => vec![Scoped::Unknown],
        };
    }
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

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let ClassLikeMemberSelector::Identifier(selector) = &call.method else {
            return;
        };
        let current = collecting.classes.last().cloned();
        let holder = match call.class {
            Expression::Identifier(identifier) => Some((text(self.names.get(identifier)), false)),
            Expression::Self_(_) | Expression::Static(_) => {
                current.clone().map(|class| return (class, true))
            }
            _ => None,
        };
        let Some((holder, special)) = holder else {
            return;
        };
        let method = selector.value;
        if method.eq_ignore_ascii_case(ADD_GLOBAL_SCOPE)
            || method.eq_ignore_ascii_case(ADD_GLOBAL_SCOPES)
        {
            let many = method.eq_ignore_ascii_case(ADD_GLOBAL_SCOPES);
            for scope in self.scopes_of(&call.argument_list, many) {
                collecting.registrations.global_scopes.insert(GlobalScope {
                    holder: holder.clone(),
                    scope,
                });
            }
            return;
        }
        let (false, Some(owner), Some(enclosing)) = (special, current, collecting.method.clone())
        else {
            return;
        };
        let model = holder;
        let event = text(method);
        if model_event_names().any(|name| return name == event) {
            collecting.registrations.events.insert(ExternalEvent {
                owner,
                method: enclosing,
                model,
                event,
            });
        }
    }
}
