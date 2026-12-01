use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet};

use mago_allocator::LocalArena;
use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::union::TUnion;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    AnonymousClass, Argument, ArgumentList, ArrayElement, Call, Class, ClassLikeMemberSelector,
    Expression, ExpressionStatement, FunctionCall, Instantiation, MethodCall, Program, Statement,
    StaticMethodCall, Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;

use super::template::{docblock_type, public_properties};
use crate::hierarchy::Hierarchy;
use crate::syntax::{argument_value, class_or_string, is_this, string_literal};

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
const MAILED: [&[u8]; 3] = [b"view", b"markdown", b"text"];
const MAILERS: [&str; 2] = [
    "Illuminate\\Mail\\Mailable",
    "Illuminate\\Notifications\\Messages\\MailMessage",
];
const TRAVERSABLE: &str = "Traversable";
const NEEDLES: [&[u8]; 5] = [
    b"view(",
    b"View::make(",
    b"Content(",
    b"markdown(",
    b"text(",
];
const ROUNDS: usize = 16;

#[derive(Debug, Clone, PartialEq, Eq)]
enum Types {
    Classes(BTreeSet<String>),
    Unknown,
}

impl Types {
    fn join(&mut self, other: Self) {
        match (&mut *self, other) {
            (Self::Classes(known), Self::Classes(more)) => known.extend(more),
            (slot, Self::Unknown) => *slot = Self::Unknown,
            (Self::Unknown, Self::Classes(_)) => {}
        }
    }

    fn of(typed: Option<String>) -> Self {
        return typed.map_or(Self::Unknown, |typed| {
            return Self::Classes(BTreeSet::from([typed]));
        });
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Typing {
    value: Types,
    items: Types,
}

impl Typing {
    const UNKNOWN: Self = Self {
        value: Types::Unknown,
        items: Types::Unknown,
    };

    fn join(&mut self, other: Self) -> bool {
        let before = self.clone();
        self.value.join(other.value);
        self.items.join(other.items);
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
pub(crate) enum Passed {
    Variable(String),
    Items(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Flow {
    pub(crate) from: Vec<String>,
    pub(crate) to: Vec<String>,
    pub(crate) inherits: bool,
    pub(crate) passed: Vec<(String, Passed)>,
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
                return match typing.value {
                    Types::Classes(classes) => Some((variable, classes)),
                    Types::Unknown => None,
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
                for (key, given) in &flow.passed {
                    let typing = match given {
                        Passed::Variable(variable) => {
                            source.get(variable).cloned().unwrap_or(Typing::UNKNOWN)
                        }
                        Passed::Items(variable) => Typing {
                            value: source
                                .get(variable)
                                .map_or(Types::Unknown, |typing| return typing.items.clone()),
                            items: Types::Unknown,
                        },
                        Passed::Unknown => Typing::UNKNOWN,
                    };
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

#[derive(Debug, Clone, Copy)]
enum Requirement {
    Always,
    MailingOwner,
    MailingReceiver(Span),
}

#[derive(Debug, Clone)]
struct Site {
    views: Vec<String>,
    key: Option<String>,
    data: Option<Data>,
    owner: Option<String>,
    requirement: Requirement,
    properties: bool,
}

#[derive(Default)]
struct Sites {
    found: Vec<Site>,
    classes: Vec<Option<String>>,
}

impl Sites {
    fn owner(&self) -> Option<String> {
        return self.classes.last().cloned().flatten();
    }
}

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

struct Rendering<'a, 'arena> {
    views: Vec<String>,
    data: Option<&'a Expression<'arena>>,
    requirement: Requirement,
    properties: bool,
}

impl<'a, 'arena> Rendering<'a, 'arena> {
    const fn plain(views: Vec<String>, data: Option<&'a Expression<'arena>>) -> Self {
        return Self {
            views,
            data,
            requirement: Requirement::Always,
            properties: false,
        };
    }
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
    ) -> Option<Rendering<'a, 'arena>> {
        let node = match expression.unparenthesized() {
            Expression::Call(Call::Function(call)) => Node::Function(call),
            Expression::Call(Call::StaticMethod(call)) => Node::Static(call),
            Expression::Call(Call::Method(call)) => Node::Method(call),
            Expression::Instantiation(instantiation) => Node::New(instantiation),
            _ => return None,
        };
        return self.rendered(node);
    }

    fn rendered<'a, 'arena>(&self, node: Node<'a, 'arena>) -> Option<Rendering<'a, 'arena>> {
        return match node {
            Node::Function(call) if self.function(call, VIEW_FUNCTION) => {
                let list = &call.argument_list;
                Some(Rendering::plain(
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
                    return Some(Rendering::plain(
                        view_name(positional(list, 0, "view")).into_iter().collect(),
                        positional(list, 1, "data"),
                    ));
                }
                if class.eq_ignore_ascii_case(ROUTE_FACADE)
                    && method.value.eq_ignore_ascii_case(VIEW_METHOD)
                {
                    return Some(Rendering::plain(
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
                let list = &call.argument_list;
                let views: Vec<String> =
                    view_name(positional(list, 0, "view")).into_iter().collect();
                let data = positional(list, 1, "data");
                let responds = matches!(call.object.unparenthesized(), Expression::Call(Call::Function(response)) if self.function(response, RESPONSE_FUNCTION));
                if responds && method.value.eq_ignore_ascii_case(VIEW_METHOD) {
                    return Some(Rendering::plain(views, data));
                }
                if !MAILED
                    .iter()
                    .any(|mailed| return method.value.eq_ignore_ascii_case(mailed))
                {
                    return None;
                }
                Some(if is_this(call.object) {
                    Rendering {
                        views,
                        data,
                        requirement: Requirement::MailingOwner,
                        properties: true,
                    }
                } else {
                    Rendering {
                        views,
                        data,
                        requirement: Requirement::MailingReceiver(call.object.span()),
                        properties: false,
                    }
                })
            }
            Node::New(Instantiation {
                class,
                argument_list: Some(list),
                ..
            }) if self
                .class(class)
                .is_some_and(|class| return class.eq_ignore_ascii_case(CONTENT)) =>
            {
                Some(Rendering {
                    views: CONTENT_VIEWS
                        .iter()
                        .filter_map(|(position, name)| {
                            return view_name(positional(list, *position, name));
                        })
                        .collect(),
                    data: positional(list, CONTENT_WITH.0, CONTENT_WITH.1),
                    requirement: Requirement::Always,
                    properties: true,
                })
            }
            _ => None,
        };
    }

    fn chained(&self, expression: &Expression<'_>) -> Option<Vec<String>> {
        if let Some(rendering) = self.rendering(expression) {
            return Some(rendering.views);
        }
        let Expression::Call(Call::Method(call)) = expression.unparenthesized() else {
            return None;
        };
        return self.chained(call.object);
    }

    fn record(&self, node: Node<'_, '_>, found: &mut Sites) {
        let Some(rendering) = self.rendered(node) else {
            return;
        };
        if rendering.views.is_empty() || rendering.data.is_none() && !rendering.properties {
            return;
        }
        let owner = found.owner();
        found.found.push(Site {
            views: rendering.views,
            key: None,
            data: rendering.data.map(|data| return Data::Array(data.span())),
            owner,
            requirement: rendering.requirement,
            properties: rendering.properties,
        });
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Sites> for Rendered<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, found: &mut Sites) {
        found.classes.push(Some(
            String::from_utf8_lossy(self.names.get(&class.name)).into_owned(),
        ));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, found: &mut Sites) {
        found.classes.pop();
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, found: &mut Sites) {
        found.classes.push(None);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, found: &mut Sites) {
        found.classes.pop();
    }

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
        let (key, data) = match positional(list, 1, "value") {
            Some(value) => {
                let Some(key) = class_or_string(self.names, first.unparenthesized()) else {
                    return;
                };
                (Some(key), Data::Entry(value.span()))
            }
            None => (None, Data::Array(first.span())),
        };
        found.found.push(Site {
            views,
            key,
            data: Some(data),
            owner: None,
            requirement: Requirement::Always,
            properties: false,
        });
    }
}

fn typing(codebase: &CodebaseMetadata, value: &TUnion) -> Typing {
    return Typing {
        value: Types::of(docblock_type(value)),
        items: items(codebase, value),
    };
}

fn items(codebase: &CodebaseMetadata, union: &TUnion) -> Types {
    let hierarchy = Hierarchy(codebase);
    let mut elements: Vec<&TUnion> = Vec::new();
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Array(TArray::List(list)) => {
                elements.push(&list.element_type);
                elements.extend(
                    list.known_elements
                        .iter()
                        .flat_map(|known| return known.values())
                        .map(|(_, element)| return element),
                );
            }
            TAtomic::Array(TArray::Keyed(keyed)) => {
                elements.extend(keyed.parameters.as_ref().map(|(_, value)| return &**value));
                elements.extend(
                    keyed
                        .known_items
                        .iter()
                        .flat_map(|known| return known.values())
                        .map(|(_, item)| return item),
                );
            }
            TAtomic::Object(TObject::Named(named))
                if hierarchy.exists(&named.name.to_string())
                    && hierarchy.is(&named.name.to_string(), TRAVERSABLE) =>
            {
                match named.get_type_parameters().and_then(<[TUnion]>::last) {
                    Some(element) => elements.push(element),
                    None => return Types::Unknown,
                }
            }
            TAtomic::Null => {}
            _ => return Types::Unknown,
        }
    }
    if elements.is_empty() {
        return Types::Unknown;
    }
    let mut found = Types::Classes(BTreeSet::new());
    for element in elements {
        found.join(Types::of(docblock_type(element)));
    }
    return found;
}

fn mailing(codebase: &CodebaseMetadata, class: &str) -> bool {
    let hierarchy = Hierarchy(codebase);
    return MAILERS.iter().any(|mailer| {
        return hierarchy.exists(class) && hierarchy.exists(mailer) && hierarchy.is(class, mailer);
    });
}

fn applies(codebase: &CodebaseMetadata, artifacts: &AnalysisArtifacts, site: &Site) -> bool {
    return match site.requirement {
        Requirement::Always => true,
        Requirement::MailingOwner => site
            .owner
            .as_deref()
            .is_some_and(|owner| return mailing(codebase, owner)),
        Requirement::MailingReceiver(span) => artifacts.get_expression_type(&span).is_some_and(|union| {
            return union.types.iter().any(|atomic| {
                return matches!(atomic, TAtomic::Object(TObject::Named(named)) if mailing(codebase, &named.name.to_string()));
            });
        }),
    };
}

fn owner_properties(codebase: &CodebaseMetadata, owner: &str) -> Variables {
    if !mailing(codebase, owner) {
        return BTreeMap::new();
    }
    return public_properties(codebase, owner)
        .into_iter()
        .filter(|public| {
            return !MAILERS
                .iter()
                .any(|mailer| return public.declaring.eq_ignore_ascii_case(mailer));
        })
        .map(|public| {
            let typing = public
                .union
                .as_ref()
                .map_or(Typing::UNKNOWN, |union| return typing(codebase, union));
            return (public.name, typing);
        })
        .collect();
}

fn typed(
    codebase: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
    sites: Sites,
) -> BTreeMap<String, Variables> {
    let mut found: BTreeMap<String, Variables> = BTreeMap::new();
    for site in sites.found {
        if !applies(codebase, artifacts, &site) {
            continue;
        }
        let mut variables: Variables = match (&site.owner, site.properties) {
            (Some(owner), true) => owner_properties(codebase, owner),
            _ => BTreeMap::new(),
        };
        match (site.data, site.key) {
            (Some(Data::Entry(span)), Some(key)) => {
                let value = artifacts
                    .get_expression_type(&span)
                    .map_or(Typing::UNKNOWN, |union| return typing(codebase, union));
                merge(&mut variables, BTreeMap::from([(key, value)]));
            }
            (Some(Data::Array(span) | Data::Entry(span)), _) => {
                if let Some(union) = artifacts.get_expression_type(&span) {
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
                                    BTreeMap::from([(key.to_string(), typing(codebase, value))]),
                                );
                            }
                        }
                    }
                }
            }
            (None, _) => {}
        }
        for view in site.views {
            merge(found.entry(view).or_default(), variables.clone());
        }
    }
    return found;
}

pub(crate) fn mentions_view(contents: &[u8]) -> bool {
    return NEEDLES.iter().any(|needle| {
        return contents
            .windows(needle.len())
            .any(|window| return window.eq_ignore_ascii_case(needle));
    });
}

fn with_arguments<R>(expression: &str, inspect: impl FnOnce(&[&Expression<'_>]) -> R) -> Option<R> {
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
        return None;
    };
    let Expression::Call(Call::Function(call)) = expression else {
        return None;
    };
    let arguments: Vec<&Expression<'_>> = call
        .argument_list
        .arguments
        .iter()
        .map(argument_value)
        .collect();
    return Some(inspect(&arguments));
}

fn variable_name(expression: &Expression<'_>) -> Option<String> {
    let Expression::Variable(Variable::Direct(variable)) = expression.unparenthesized() else {
        return None;
    };
    return Some(
        String::from_utf8_lossy(variable.name.strip_prefix(b"$").unwrap_or(variable.name))
            .into_owned(),
    );
}

pub(crate) fn passed(expression: &str, position: usize) -> Vec<(String, Passed)> {
    return with_arguments(expression, |arguments| {
        let Some(data) = arguments.get(position) else {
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
                let given = variable_name(pair.value).map_or(Passed::Unknown, Passed::Variable);
                return Some((key, given));
            })
            .collect();
    })
    .unwrap_or_default();
}

pub(crate) fn each(expression: &str) -> Vec<(String, Passed)> {
    return with_arguments(expression, |arguments| {
        let item = arguments
            .get(2)
            .and_then(|item| return string_literal(item.unparenthesized()));
        let Some(item) = item else {
            return Vec::new();
        };
        let given = arguments
            .get(1)
            .and_then(|items| return variable_name(items))
            .map_or(Passed::Unknown, Passed::Items);
        return vec![(item, given)];
    })
    .unwrap_or_default();
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Renders(BTreeMap<String, Variables>);

impl Renders {
    pub(crate) fn of(
        codebase: &CodebaseMetadata,
        file: &File,
        program: &Program<'_>,
        names: &ResolvedNames<'_>,
        analysed: Option<&AnalysisArtifacts>,
    ) -> Self {
        if !mentions_view(file.contents.as_ref()) {
            return Self::default();
        }
        let Some(artifacts) = analysed else {
            return Self::default();
        };
        let mut sites = Sites::default();
        Rendered { names }.walk_program(program, &mut sites);
        return Self(typed(codebase, artifacts, sites));
    }
}

pub(crate) fn collect<'r>(
    renderings: impl Iterator<Item = &'r Renders>,
    flows: &[Flow],
) -> ViewData {
    let mut data = ViewData::default();
    for rendering in renderings {
        for (view, variables) in &rendering.0 {
            merge(data.0.entry(view.clone()).or_default(), variables.clone());
        }
    }
    data.flow(flows);
    return data;
}
