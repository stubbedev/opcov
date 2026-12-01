use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet};

use mago_allocator::LocalArena;
use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Argument, ArgumentList, ArrayElement, Call, ClassLikeMemberSelector, Expression,
    ExpressionStatement, FunctionCall, Instantiation, MethodCall, Statement, StaticMethodCall,
    Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use super::template::docblock_type;
use crate::analysis::{Context, with_analysis};
use crate::syntax::{argument_value, class_or_string, string_literal};

const VIEW_FUNCTION: &[u8] = b"view";
const RESPONSE_FUNCTION: &[u8] = b"response";
const VIEW_FACADE: &str = "Illuminate\\Support\\Facades\\View";
const ROUTE_FACADE: &str = "Illuminate\\Support\\Facades\\Route";
const CONTENT: &str = "Illuminate\\Mail\\Mailables\\Content";
const MAKE: &[u8] = b"make";
const VIEW_METHOD: &[u8] = b"view";
const WITH: &[u8] = b"with";
const CONTENT_VIEWS: [(usize, &str); 4] = [(0, "view"), (1, "html"), (2, "text"), (3, "markdown")];
const CONTENT_WITH: (usize, &str) = (4, "with");
const NEEDLES: [&[u8]; 3] = [b"view(", b"View::make(", b"Content("];
const ROUNDS: usize = 16;

#[derive(Debug, Clone, PartialEq, Eq)]
enum Typing {
    Classes(BTreeSet<String>),
    Unknown,
}

impl Typing {
    fn join(&mut self, other: Self) -> bool {
        let before = self.clone();
        match (&mut *self, other) {
            (Self::Classes(known), Self::Classes(more)) => known.extend(more),
            (slot, Self::Unknown) => *slot = Self::Unknown,
            (Self::Unknown, Self::Classes(_)) => {}
        }
        return *self != before;
    }
}

type Variables = BTreeMap<String, Typing>;

fn merge(into: &mut Variables, from: Variables) -> bool {
    let mut changed = false;
    for (variable, typing) in from {
        if let Some(known) = into.get_mut(&variable) {
            changed |= known.join(typing);
        } else {
            into.insert(variable, typing);
            changed = true;
        }
    }
    return changed;
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Flow {
    pub(crate) from: Vec<String>,
    pub(crate) to: Vec<String>,
    pub(crate) inherits: bool,
    pub(crate) passed: Vec<(String, Option<String>)>,
}

#[derive(Debug, Default)]
pub(crate) struct ViewData(BTreeMap<String, Variables>);

impl ViewData {
    fn typings(&self, names: &[String]) -> Variables {
        let mut merged: Variables = BTreeMap::new();
        for name in names {
            if let Some(variables) = self.0.get(name) {
                merge(&mut merged, variables.clone());
            }
        }
        return merged;
    }

    pub(crate) fn variables(&self, names: &[String]) -> BTreeMap<String, BTreeSet<String>> {
        return self
            .typings(names)
            .into_iter()
            .filter_map(|(variable, typing)| {
                return match typing {
                    Typing::Classes(classes) => Some((variable, classes)),
                    Typing::Unknown => None,
                };
            })
            .collect();
    }

    fn flow(&mut self, flows: &[Flow]) {
        for _ in 0..ROUNDS {
            let mut changed = false;
            for flow in flows {
                let source = self.typings(&flow.from);
                let mut passed: Variables = if flow.inherits {
                    source.clone()
                } else {
                    BTreeMap::new()
                };
                for (key, variable) in &flow.passed {
                    let typing = variable
                        .as_ref()
                        .and_then(|variable| return source.get(variable).cloned())
                        .unwrap_or(Typing::Unknown);
                    merge(&mut passed, BTreeMap::from([(key.clone(), typing)]));
                }
                for name in &flow.to {
                    changed |= merge(self.0.entry(name.clone()).or_default(), passed.clone());
                }
            }
            if !changed {
                return;
            }
        }
    }
}

#[derive(Debug, Clone, Copy)]
enum Data {
    Array(Span),
    Entry(Span),
}

type Sites = Vec<(Vec<String>, Option<String>, Data)>;

#[derive(Clone, Copy)]
enum Node<'a, 'arena> {
    Function(&'a FunctionCall<'arena>),
    Static(&'a StaticMethodCall<'arena>),
    Method(&'a MethodCall<'arena>),
    New(&'a Instantiation<'arena>),
}

struct Rendered<'r, 'arena> {
    names: &'r ResolvedNames<'arena>,
}

fn positional<'a, 'arena>(
    list: &'a ArgumentList<'arena>,
    position: usize,
    name: &str,
) -> Option<&'a Expression<'arena>> {
    return list
        .arguments
        .iter()
        .enumerate()
        .find_map(|(at, argument)| {
            return match argument {
                Argument::Named(named) if named.name.value == name.as_bytes() => Some(named.value),
                Argument::Positional(positional) if at == position => Some(positional.value),
                Argument::Named(_) | Argument::Positional(_) => None,
            };
        });
}

fn view_name(expression: Option<&Expression<'_>>) -> Option<String> {
    return expression
        .and_then(|view| return string_literal(view.unparenthesized()))
        .map(|view| return view.replace('/', "."));
}

impl Rendered<'_, '_> {
    fn function(&self, call: &FunctionCall<'_>, wanted: &[u8]) -> bool {
        let Expression::Identifier(function) = call.function else {
            return false;
        };
        return self.names.get(function).eq_ignore_ascii_case(wanted)
            || function.value().eq_ignore_ascii_case(wanted);
    }

    fn class(&self, expression: &Expression<'_>) -> Option<String> {
        let Expression::Identifier(class) = expression else {
            return None;
        };
        return Some(String::from_utf8_lossy(self.names.get(class)).into_owned());
    }

    fn rendering<'a, 'arena>(
        &self,
        expression: &'a Expression<'arena>,
    ) -> Option<(Vec<String>, Option<&'a Expression<'arena>>)> {
        let node = match expression.unparenthesized() {
            Expression::Call(Call::Function(call)) => Node::Function(call),
            Expression::Call(Call::StaticMethod(call)) => Node::Static(call),
            Expression::Call(Call::Method(call)) => Node::Method(call),
            Expression::Instantiation(instantiation) => Node::New(instantiation),
            _ => return None,
        };
        return self.rendered(node);
    }

    fn rendered<'a, 'arena>(
        &self,
        node: Node<'a, 'arena>,
    ) -> Option<(Vec<String>, Option<&'a Expression<'arena>>)> {
        return match node {
            Node::Function(call) if self.function(call, VIEW_FUNCTION) => {
                let list = &call.argument_list;
                Some((
                    view_name(positional(list, 0, "view")).into_iter().collect(),
                    positional(list, 1, "data"),
                ))
            }
            Node::Static(call) => {
                let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                    return None;
                };
                let class = self.class(call.class)?;
                let list = &call.argument_list;
                if class.eq_ignore_ascii_case(VIEW_FACADE)
                    && method.value.eq_ignore_ascii_case(MAKE)
                {
                    return Some((
                        view_name(positional(list, 0, "view")).into_iter().collect(),
                        positional(list, 1, "data"),
                    ));
                }
                if class.eq_ignore_ascii_case(ROUTE_FACADE)
                    && method.value.eq_ignore_ascii_case(VIEW_METHOD)
                {
                    return Some((
                        view_name(positional(list, 1, "view")).into_iter().collect(),
                        positional(list, 2, "data"),
                    ));
                }
                None
            }
            Node::Method(call) => {
                let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                    return None;
                };
                let responds = matches!(call.object.unparenthesized(), Expression::Call(Call::Function(response)) if self.function(response, RESPONSE_FUNCTION));
                if !responds || !method.value.eq_ignore_ascii_case(VIEW_METHOD) {
                    return None;
                }
                let list = &call.argument_list;
                Some((
                    view_name(positional(list, 0, "view")).into_iter().collect(),
                    positional(list, 1, "data"),
                ))
            }
            Node::New(Instantiation {
                class,
                argument_list: Some(list),
                ..
            }) if self
                .class(class)
                .is_some_and(|class| return class.eq_ignore_ascii_case(CONTENT)) =>
            {
                Some((
                    CONTENT_VIEWS
                        .iter()
                        .filter_map(|(position, name)| {
                            return view_name(positional(list, *position, name));
                        })
                        .collect(),
                    positional(list, CONTENT_WITH.0, CONTENT_WITH.1),
                ))
            }
            _ => None,
        };
    }

    fn chained(&self, expression: &Expression<'_>) -> Option<Vec<String>> {
        if let Some((views, _)) = self.rendering(expression) {
            return Some(views);
        }
        let Expression::Call(Call::Method(call)) = expression.unparenthesized() else {
            return None;
        };
        return self.chained(call.object);
    }

    fn record(&self, node: Node<'_, '_>, found: &mut Sites) {
        if let Some((views, Some(data))) = self.rendered(node)
            && !views.is_empty()
        {
            found.push((views, None, Data::Array(data.span())));
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Sites> for Rendered<'_, 'arena> {
    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, found: &mut Sites) {
        self.record(Node::Function(call), found);
    }

    fn walk_in_static_method_call(&self, call: &'ast StaticMethodCall<'arena>, found: &mut Sites) {
        self.record(Node::Static(call), found);
    }

    fn walk_in_instantiation(&self, instantiation: &'ast Instantiation<'arena>, found: &mut Sites) {
        self.record(Node::New(instantiation), found);
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, found: &mut Sites) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        if !method.value.eq_ignore_ascii_case(WITH) {
            self.record(Node::Method(call), found);
            return;
        }
        let Some(views) = self
            .chained(call.object)
            .filter(|views| return !views.is_empty())
        else {
            return;
        };
        let list = &call.argument_list;
        let Some(first) = positional(list, 0, "key") else {
            return;
        };
        match positional(list, 1, "value") {
            Some(value) => {
                let key = class_or_string(self.names, first.unparenthesized());
                if let Some(key) = key {
                    found.push((views, Some(key), Data::Entry(value.span())));
                }
            }
            None => found.push((views, None, Data::Array(first.span()))),
        }
    }
}

fn typing(value: &mago_codex::ttype::union::TUnion) -> Typing {
    return docblock_type(value).map_or(Typing::Unknown, |typed| {
        return Typing::Classes(BTreeSet::from([typed]));
    });
}

fn typed(artifacts: &AnalysisArtifacts, sites: Sites) -> BTreeMap<String, Variables> {
    let mut found: BTreeMap<String, Variables> = BTreeMap::new();
    for (views, key, data) in sites {
        let mut variables: Variables = BTreeMap::new();
        match (data, key) {
            (Data::Entry(span), Some(key)) => {
                let value = artifacts
                    .get_expression_type(&span)
                    .map_or(Typing::Unknown, |union| return typing(union));
                variables.insert(key, value);
            }
            (Data::Array(span), _) | (Data::Entry(span), None) => {
                let Some(union) = artifacts.get_expression_type(&span) else {
                    continue;
                };
                for atomic in union.types.iter() {
                    let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
                        continue;
                    };
                    for (key, (_, value)) in keyed
                        .known_items
                        .iter()
                        .flat_map(|items| return items.iter())
                    {
                        if let ArrayKey::String(key) = key {
                            merge(
                                &mut variables,
                                BTreeMap::from([(key.to_string(), typing(value))]),
                            );
                        }
                    }
                }
            }
        }
        for view in views {
            merge(found.entry(view).or_default(), variables.clone());
        }
    }
    return found;
}

fn mentions_view(contents: &[u8]) -> bool {
    return NEEDLES.iter().any(|needle| {
        return contents
            .windows(needle.len())
            .any(|window| return window.eq_ignore_ascii_case(needle));
    });
}

pub(crate) fn passed(expression: &str, position: usize) -> Vec<(String, Option<String>)> {
    let source = format!("<?php f({expression});");
    let file = File::ephemeral(
        Cow::Borrowed(b"passed.php".as_slice()),
        Cow::Owned(source.into_bytes()),
    );
    let arena = LocalArena::new();
    let program = parse_file(&arena, &file);
    let Some(Statement::Expression(ExpressionStatement { expression, .. })) = program
        .statements
        .iter()
        .find(|statement| return matches!(statement, Statement::Expression(_)))
    else {
        return Vec::new();
    };
    let Expression::Call(Call::Function(call)) = expression else {
        return Vec::new();
    };
    let Some(data) = call
        .argument_list
        .arguments
        .iter()
        .nth(position)
        .map(argument_value)
    else {
        return Vec::new();
    };
    let elements = match data.unparenthesized() {
        Expression::Array(array) => array.elements.as_slice(),
        Expression::LegacyArray(array) => array.elements.as_slice(),
        _ => return Vec::new(),
    };
    return elements
        .iter()
        .filter_map(|element| {
            let ArrayElement::KeyValue(pair) = element else {
                return None;
            };
            let key = string_literal(pair.key.unparenthesized())?;
            let variable = match pair.value.unparenthesized() {
                Expression::Variable(Variable::Direct(variable)) => Some(
                    String::from_utf8_lossy(
                        variable.name.strip_prefix(b"$").unwrap_or(variable.name),
                    )
                    .into_owned(),
                ),
                _ => None,
            };
            return Some((key, variable));
        })
        .collect();
}

pub(crate) fn collect(context: &Context<'_>, files: &[&File], flows: &[Flow]) -> ViewData {
    let found: Vec<BTreeMap<String, Variables>> = files
        .par_iter()
        .filter(|file| return mentions_view(file.contents.as_ref()))
        .map(|file| {
            return with_analysis(context, file, |program, names, analysed| {
                let mut sites = Sites::new();
                Rendered { names }.walk_program(program, &mut sites);
                return analysed.map_or_else(
                    |_| return BTreeMap::new(),
                    |artifacts| return typed(artifacts, sites),
                );
            });
        })
        .collect();
    let mut data = ViewData::default();
    for file in found {
        for (view, variables) in file {
            merge(data.0.entry(view).or_default(), variables);
        }
    }
    data.flow(flows);
    return data;
}
