use std::collections::BTreeSet;

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    ArgumentList, ArrayElement, Call, ClassLikeMemberSelector, Expression, MethodCall, Program,
    StaticMethodCall,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::syntax::{
    argument_value, callable_pair, class_callback, class_or_string, string_literal,
};

const VALIDATOR_FACADE: &str = "Illuminate\\Support\\Facades\\Validator";
const VALIDATION_FACTORY: &str = "Illuminate\\Contracts\\Validation\\Factory";
const VALIDATOR_KEY: &str = "validator";
const EXTENDS: [(&str, &str); 4] = [
    ("extend", "validate"),
    ("extendImplicit", "validate"),
    ("extendDependent", "validate"),
    ("replacer", "replace"),
];
const APPLICATION_FUNCTIONS: [&str; 2] = ["app", "resolve"];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Action {
    pub(crate) class: String,
    pub(crate) method: String,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct Extension {
    rule: String,
    action: Action,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Requests {
    extensions: BTreeSet<Extension>,
}

impl Requests {
    pub(crate) fn extend(&mut self, other: Self) {
        self.extensions.extend(other.extensions);
    }

    pub(crate) fn extensions(&self) -> impl Iterator<Item = (&str, &Action)> {
        return self
            .extensions
            .iter()
            .map(|extension| return (extension.rule.as_str(), &extension.action));
    }
}

fn studly(name: &str) -> String {
    return name
        .split(|character: char| {
            return character.is_whitespace() || character == '_' || character == '-';
        })
        .filter(|word| return !word.is_empty())
        .map(|word| {
            let mut characters = word.chars();
            return characters.next().map_or_else(String::new, |first| {
                return first.to_uppercase().chain(characters).collect();
            });
        })
        .collect();
}

fn snake(name: &str) -> String {
    if name
        .chars()
        .all(|character| return character.is_ascii_lowercase())
    {
        return name.to_owned();
    }
    let words: String = name
        .split_whitespace()
        .map(|word| {
            let mut characters = word.chars();
            return characters.next().map_or_else(String::new, |first| {
                return first.to_uppercase().chain(characters).collect::<String>();
            });
        })
        .collect();
    let mut snaked = String::with_capacity(words.len().saturating_mul(2));
    for (position, character) in words.chars().enumerate() {
        if position > 0 && character.is_uppercase() {
            snaked.push('_');
        }
        snaked.extend(character.to_lowercase());
    }
    return snaked;
}

fn registered_rule(name: &str) -> String {
    return snake(name);
}

pub(crate) fn rule_spellings(rule: &str) -> [String; 3] {
    return [rule.to_owned(), studly(rule), rule.replace('_', "-")];
}

fn rule_names(text: &str) -> Vec<String> {
    return text
        .split('|')
        .map(|rule| {
            return rule
                .split_once(':')
                .map_or(rule, |(name, _)| return name)
                .trim();
        })
        .filter(|rule| return !rule.is_empty())
        .map(|rule| return snake(&studly(rule)))
        .collect();
}

pub(crate) fn array_rule_names(expression: &Expression<'_>, found: &mut Vec<String>) {
    if let Some(text) = string_literal(expression.unparenthesized()) {
        found.extend(rule_names(&text));
        return;
    }
    for element in elements(expression) {
        match element {
            ArrayElement::KeyValue(pair) => array_rule_names(pair.value, found),
            ArrayElement::Value(value) => array_rule_names(value.value, found),
            ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {}
        }
    }
}

fn elements<'a, 'arena>(expression: &'a Expression<'arena>) -> &'a [ArrayElement<'arena>] {
    return match expression.unparenthesized() {
        Expression::Array(array) => array.elements.as_slice(),
        Expression::LegacyArray(array) => array.elements.as_slice(),
        _ => &[],
    };
}

fn member(selector: &ClassLikeMemberSelector<'_>) -> Option<String> {
    let ClassLikeMemberSelector::Identifier(identifier) = selector else {
        return None;
    };
    return Some(String::from_utf8_lossy(identifier.value).into_owned());
}

fn positional<'a, 'arena>(arguments: &'a ArgumentList<'arena>) -> Vec<&'a Expression<'arena>> {
    return arguments.arguments.iter().map(argument_value).collect();
}

#[derive(Default)]
struct Collecting {
    found: Requests,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Requests {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.found;
}

impl Collector<'_, '_> {
    fn resolved_class(&self, class: &Expression<'_>) -> Option<String> {
        let Expression::Identifier(identifier) = class else {
            return None;
        };
        return Some(String::from_utf8_lossy(self.names.get(identifier)).into_owned());
    }

    fn is_class(&self, class: &Expression<'_>, wanted: &str) -> bool {
        return self
            .resolved_class(class)
            .is_some_and(|resolved| return resolved.eq_ignore_ascii_case(wanted));
    }

    fn validator_receiver(&self, object: &Expression<'_>) -> bool {
        let names_validator = |key: &Expression<'_>| {
            return class_or_string(self.names, key).is_some_and(|key| {
                return key == VALIDATOR_KEY || key.eq_ignore_ascii_case(VALIDATION_FACTORY);
            });
        };
        return match object.unparenthesized() {
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(identifier) = call.function else {
                    return false;
                };
                let function = String::from_utf8_lossy(identifier.value());
                APPLICATION_FUNCTIONS
                    .iter()
                    .any(|wanted| return function.eq_ignore_ascii_case(wanted))
                    && positional(&call.argument_list)
                        .first()
                        .is_some_and(|key| return names_validator(key))
            }
            Expression::Call(Call::Method(call)) => {
                member(&call.method).is_some_and(|name| return name.eq_ignore_ascii_case("make"))
                    && positional(&call.argument_list)
                        .first()
                        .is_some_and(|key| return names_validator(key))
            }
            Expression::ArrayAccess(access) => names_validator(access.index),
            _ => false,
        };
    }

    fn extension(&self, member: &str, arguments: &ArgumentList<'_>, collecting: &mut Collecting) {
        let Some((_, default)) = EXTENDS
            .iter()
            .find(|(name, _)| return name.eq_ignore_ascii_case(member))
        else {
            return;
        };
        let arguments = positional(arguments);
        let (Some(rule), Some(extension)) = (
            arguments
                .first()
                .and_then(|rule| return string_literal(rule)),
            arguments.get(1),
        ) else {
            return;
        };
        let action = if let Some((holder, method)) = callable_pair(extension) {
            class_or_string(self.names, holder)
                .zip(string_literal(method))
                .map(|(class, method)| {
                    return Action {
                        class: class.trim_start_matches('\\').to_owned(),
                        method,
                    };
                })
        } else {
            class_or_string(self.names, extension).map(|text| {
                return class_callback(&text).map_or_else(
                    || {
                        return Action {
                            class: text.trim_start_matches('\\').to_owned(),
                            method: (*default).to_owned(),
                        };
                    },
                    |(class, method)| {
                        return Action {
                            class: class.to_owned(),
                            method: method.to_owned(),
                        };
                    },
                );
            })
        };
        if let Some(action) = action {
            collecting.found.extensions.insert(Extension {
                rule: registered_rule(&rule),
                action,
            });
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        if self.validator_receiver(call.object)
            && let Some(name) = member(&call.method)
        {
            self.extension(&name, &call.argument_list, collecting);
        }
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        if self.is_class(call.class, VALIDATOR_FACADE)
            && let Some(name) = member(&call.method)
        {
            self.extension(&name, &call.argument_list, collecting);
        }
    }
}
