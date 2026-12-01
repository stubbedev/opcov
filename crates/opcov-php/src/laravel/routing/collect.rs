use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Argument, ArgumentList, Array, ArrayElement, ArrowFunction, BinaryOperator, Class,
    ClassLikeMemberSelector, Closure, CompositeString, Enum, Expression, ExpressionStatement,
    IncludeConstruct, IncludeOnceConstruct, LegacyArray, MethodCall, Program, RequireConstruct,
    RequireOnceConstruct, StaticMethodCall, StringPart, Trait, Variable,
};
use mago_syntax::walker::Walker;

use super::{
    Context, Defined, Group, Handler, Kind, Names, Registered, Registration, Resource, RouteScript,
    Text,
};
use crate::syntax::{argument_value, class_constant, string_literal};

const ROUTE_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\Route";
const ROUTE_ALIAS: &[u8] = b"Route";
const ROUTER_VARIABLE: &[u8] = b"$router";
const GET: &str = "GET";
const POST: &str = "POST";
const PUT: &str = "PUT";
const PATCH: &str = "PATCH";
const DELETE: &str = "DELETE";
const OPTIONS: &str = "OPTIONS";
const QUERY: &str = "QUERY";
const VERBS: [&str; 7] = [GET, "HEAD", POST, PUT, PATCH, DELETE, OPTIONS];
const API_PREFIX: &str = "api";
const WEB_GROUP: &str = "web";
const API_GROUP: &str = "api";
const FALLBACK_URI: &str = "{fallbackPlaceholder}";
const API_RESOURCE_ACTIONS: [&str; 5] = ["index", "show", "store", "update", "destroy"];
const API_SINGLETON_ACTIONS: [&str; 4] = ["store", "show", "update", "destroy"];

#[derive(Default)]
pub(super) struct Collecting {
    pub(super) script: RouteScript,
    classes: Vec<Option<String>>,
    groups: Vec<Group>,
    pending: Vec<(u32, Group)>,
    entered: Vec<bool>,
}

impl Collecting {
    fn class(&self) -> Option<String> {
        return self.classes.last().cloned().flatten();
    }

    fn context(&mut self, offset: u32, extra: Option<Group>) {
        self.hinted(offset, extra, None);
    }

    fn hinted(&mut self, offset: u32, extra: Option<Group>, file: Option<String>) {
        let mut groups = self.groups.clone();
        groups.extend(extra);
        self.script.contexts.push(Context {
            offset,
            groups,
            file,
        });
    }

    fn enter_callback(&mut self, offset: u32) {
        let found = self
            .pending
            .iter()
            .rposition(|(at, _)| return *at == offset);
        let Some(position) = found else {
            self.entered.push(false);
            return;
        };
        let (_, group) = self.pending.remove(position);
        self.groups.push(group);
        self.entered.push(true);
    }

    fn leave_callback(&mut self) {
        if self.entered.pop() == Some(true) {
            self.groups.pop();
        }
    }
}

pub(super) struct Collector<'n, 'arena> {
    pub(super) names: &'n ResolvedNames<'arena>,
}

struct Link<'a, 'arena> {
    method: String,
    arguments: &'a ArgumentList<'arena>,
}

enum Root {
    Router,
    Registrar,
}

fn lower(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).to_ascii_lowercase();
}

fn values<'a, 'arena>(arguments: &'a ArgumentList<'arena>) -> Vec<&'a Expression<'arena>> {
    return arguments.arguments.iter().map(argument_value).collect();
}

fn named<'a, 'arena>(
    arguments: &'a ArgumentList<'arena>,
    position: usize,
    name: &str,
) -> Option<&'a Expression<'arena>> {
    let named = arguments.arguments.iter().find_map(|argument| {
        return match argument {
            Argument::Named(named) if named.name.value.eq_ignore_ascii_case(name.as_bytes()) => {
                Some(named.value)
            }
            Argument::Named(_) | Argument::Positional(_) => None,
        };
    });
    return named.or_else(|| {
        return match arguments.arguments.get(position)? {
            Argument::Positional(positional) => Some(positional.value),
            Argument::Named(_) => None,
        };
    });
}

fn elements<'a, 'arena>(expression: &'a Expression<'arena>) -> Option<&'a [ArrayElement<'arena>]> {
    return match expression.unparenthesized() {
        Expression::Array(Array { elements, .. })
        | Expression::LegacyArray(LegacyArray { elements, .. }) => Some(elements.as_slice()),
        _ => None,
    };
}

const fn is_callback(expression: &Expression<'_>) -> bool {
    return matches!(
        expression.unparenthesized(),
        Expression::Closure(_) | Expression::ArrowFunction(_)
    );
}

fn known_list(texts: &[Text]) -> Option<Vec<String>> {
    return texts
        .iter()
        .map(|text| {
            return match text {
                Text::Known(known) => Some(known.clone()),
                Text::Unknown => None,
            };
        })
        .collect();
}

fn file_name(expression: &Expression<'_>) -> Option<String> {
    let expression = expression.unparenthesized();
    if let Some(literal) = string_literal(expression) {
        return literal
            .rsplit('/')
            .next()
            .filter(|name| return !name.is_empty())
            .map(str::to_owned);
    }
    return match expression {
        Expression::Binary(binary)
            if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
        {
            file_name(binary.rhs)
        }
        Expression::Call(mago_syntax::cst::Call::Function(call)) => values(&call.argument_list)
            .first()
            .and_then(|first| return file_name(first)),
        _ => None,
    };
}

impl Collector<'_, '_> {
    fn text(&self, expression: &Expression<'_>) -> Text {
        let expression = expression.unparenthesized();
        if let Some(literal) = string_literal(expression) {
            return Text::Known(literal);
        }
        if let Some(class) = class_constant(self.names, expression) {
            return Text::Known(class);
        }
        return match expression {
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
            {
                match (self.text(binary.lhs), self.text(binary.rhs)) {
                    (Text::Known(left), Text::Known(right)) => {
                        Text::Known(format!("{left}{right}"))
                    }
                    _ => Text::Unknown,
                }
            }
            Expression::CompositeString(CompositeString::Interpolated(interpolated)) => {
                let mut joined = String::new();
                for part in &interpolated.parts {
                    let StringPart::Literal(literal) = part else {
                        return Text::Unknown;
                    };
                    let Some(value) = literal.value else {
                        return Text::Unknown;
                    };
                    joined.push_str(&String::from_utf8_lossy(value));
                }
                Text::Known(joined)
            }
            _ => Text::Unknown,
        };
    }

    fn texts(&self, expression: &Expression<'_>) -> Vec<Text> {
        let Some(elements) = elements(expression) else {
            return vec![self.text(expression)];
        };
        return elements
            .iter()
            .map(|element| {
                return match element {
                    ArrayElement::Value(value) => self.text(value.value),
                    ArrayElement::KeyValue(pair) => self.text(pair.value),
                    ArrayElement::Variadic(_) | ArrayElement::Missing(_) => Text::Unknown,
                };
            })
            .collect();
    }

    fn spread_texts(&self, arguments: &ArgumentList<'_>) -> Vec<Text> {
        let values = values(arguments);
        return match values.as_slice() {
            [single] => self.texts(single),
            many => many.iter().map(|value| return self.text(value)).collect(),
        };
    }

    fn keyed<'a, 'arena>(
        &self,
        expression: &'a Expression<'arena>,
    ) -> Option<Vec<(Text, &'a Expression<'arena>)>> {
        let elements = elements(expression)?;
        return Some(
            elements
                .iter()
                .filter_map(|element| {
                    return match element {
                        ArrayElement::KeyValue(pair) => Some((self.text(pair.key), pair.value)),
                        ArrayElement::Value(_)
                        | ArrayElement::Variadic(_)
                        | ArrayElement::Missing(_) => None,
                    };
                })
                .collect(),
        );
    }

    fn is_router(&self, expression: &Expression<'_>) -> bool {
        return match expression.unparenthesized() {
            Expression::Identifier(identifier) => {
                let name = self.names.get(identifier);
                name.eq_ignore_ascii_case(ROUTE_FACADE) || name.eq_ignore_ascii_case(ROUTE_ALIAS)
            }
            _ => false,
        };
    }

    fn chain<'a, 'arena>(
        &self,
        expression: &'a Expression<'arena>,
        links: &mut Vec<Link<'a, 'arena>>,
    ) -> Option<Root> {
        return match expression.unparenthesized() {
            Expression::Call(mago_syntax::cst::Call::Method(MethodCall {
                object,
                method: ClassLikeMemberSelector::Identifier(method),
                argument_list,
                ..
            })) => {
                if let Expression::Variable(Variable::Direct(variable)) = object.unparenthesized()
                    && variable.name == ROUTER_VARIABLE
                {
                    links.push(Link {
                        method: lower(method.value),
                        arguments: argument_list,
                    });
                    return Some(Root::Router);
                }
                let root = self.chain(object, links)?;
                links.push(Link {
                    method: lower(method.value),
                    arguments: argument_list,
                });
                Some(root)
            }
            Expression::Call(mago_syntax::cst::Call::StaticMethod(StaticMethodCall {
                class,
                method: ClassLikeMemberSelector::Identifier(method),
                argument_list,
                ..
            })) if self.is_router(class) => {
                links.push(Link {
                    method: lower(method.value),
                    arguments: argument_list,
                });
                Some(Root::Registrar)
            }
            _ => None,
        };
    }

    fn attribute(&self, group: &mut Group, method: &str, arguments: &ArgumentList<'_>) -> bool {
        let first = values(arguments).first().copied();
        let text = || return first.map_or(Text::Unknown, |value| return self.text(value));
        match method {
            "prefix" => group.prefix = Some(text()),
            "name" | "as" => group.name = Some(text()),
            "namespace" => group.namespace = Some(text()),
            "controller" => group.controller = Some(text()),
            "domain" => group.domain = Some(text()),
            "middleware" => group.middleware.extend(self.spread_texts(arguments)),
            "withoutmiddleware" => group.excluded.extend(self.spread_texts(arguments)),
            "where"
            | "can"
            | "scopebindings"
            | "withoutscopedbindings"
            | "missing"
            | "metadata"
            | "wherenumber"
            | "wherealpha"
            | "wherealphanumeric"
            | "whereuuid"
            | "whereulid"
            | "wherein" => {}
            _ => return false,
        }
        return true;
    }

    fn group_array(&self, expression: &Expression<'_>) -> Group {
        let mut group = Group::default();
        let Some(pairs) = self.keyed(expression) else {
            return Group::unknown();
        };
        for (key, value) in pairs {
            let Text::Known(key) = key else {
                return Group::unknown();
            };
            match key.as_str() {
                "prefix" => group.prefix = Some(self.text(value)),
                "as" => group.name = Some(self.text(value)),
                "namespace" => group.namespace = Some(self.text(value)),
                "controller" => group.controller = Some(self.text(value)),
                "domain" => group.domain = Some(self.text(value)),
                "middleware" => group.middleware.extend(self.texts(value)),
                "excluded_middleware" => group.excluded.extend(self.texts(value)),
                _ => {}
            }
        }
        return group;
    }

    fn handler(&self, expression: Option<&Expression<'_>>, attributes: &mut Group) -> Handler {
        let Some(expression) = expression else {
            return Handler::Closure;
        };
        if is_callback(expression) {
            return Handler::Closure;
        }
        let Some(elements) = elements(expression) else {
            return Handler::Text(self.text(expression));
        };
        if let [ArrayElement::Value(class), ArrayElement::Value(method)] = elements
            && let Text::Known(class) = self.text(class.value)
        {
            return Handler::Pair {
                class,
                method: self.text(method.value),
            };
        }
        let mut handler = Handler::Unknown;
        for element in elements {
            match element {
                ArrayElement::KeyValue(pair) => {
                    let Text::Known(key) = self.text(pair.key) else {
                        return Handler::Unknown;
                    };
                    match key.as_str() {
                        "uses" if is_callback(pair.value) => handler = Handler::Closure,
                        "uses" => handler = Handler::Text(self.text(pair.value)),
                        "as" => attributes.name = Some(self.text(pair.value)),
                        "prefix" => attributes.prefix = Some(self.text(pair.value)),
                        "domain" => attributes.domain = Some(self.text(pair.value)),
                        "middleware" => {
                            attributes.middleware = self.texts(pair.value);
                        }
                        "excluded_middleware" => attributes.excluded = self.texts(pair.value),
                        _ => {}
                    }
                }
                ArrayElement::Value(value) if is_callback(value.value) => {
                    handler = Handler::Closure;
                }
                ArrayElement::Value(_) | ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {}
            }
        }
        return handler;
    }

    fn verbs(&self, method: &str, arguments: &ArgumentList<'_>) -> Option<(Vec<String>, usize)> {
        let one = |verb: &str| return Some((vec![verb.to_owned()], 0));
        return match method {
            "get" | "view" => one(GET),
            "post" => one(POST),
            "put" => one(PUT),
            "patch" => one(PATCH),
            "delete" => one(DELETE),
            "options" => one(OPTIONS),
            "query" => one(QUERY),
            "any" | "redirect" | "permanentredirect" => Some((
                VERBS.iter().map(|verb| return (*verb).to_owned()).collect(),
                0,
            )),
            "match" => {
                let methods = named(arguments, 0, "methods")?;
                let verbs = known_list(&self.texts(methods))?
                    .into_iter()
                    .map(|verb| return verb.to_ascii_uppercase())
                    .collect();
                Some((verbs, 1))
            }
            _ => None,
        };
    }

    fn defined(
        &self,
        method: &str,
        arguments: &ArgumentList<'_>,
        registrar: &Group,
    ) -> Option<Defined> {
        let mut attributes = registrar.clone();
        if method == "fallback" {
            let handler = self.handler(named(arguments, 0, "action"), &mut attributes);
            return Some(Defined {
                methods: vec![GET.to_owned()],
                uri: Text::Known(FALLBACK_URI.to_owned()),
                handler,
                attributes,
                names: Vec::new(),
                prefixes: Vec::new(),
            });
        }
        let (methods, shift) = self.verbs(method, arguments)?;
        let uri = named(arguments, shift, "uri").map_or(Text::Unknown, |uri| return self.text(uri));
        let handler = match method {
            "view" | "redirect" | "permanentredirect" => Handler::Closure,
            _ => self.handler(
                named(arguments, shift.saturating_add(1), "action"),
                &mut attributes,
            ),
        };
        return Some(Defined {
            methods,
            uri,
            handler,
            attributes,
            names: Vec::new(),
            prefixes: Vec::new(),
        });
    }

    fn resources(
        &self,
        method: &str,
        arguments: &ArgumentList<'_>,
        registrar: &Group,
    ) -> Option<Vec<Resource>> {
        let (kind, api, many) = match method {
            "resource" => (Kind::Resource, false, false),
            "apiresource" => (Kind::Resource, true, false),
            "resources" => (Kind::Resource, false, true),
            "apiresources" => (Kind::Resource, true, true),
            "singleton" => (Kind::Singleton, false, false),
            "apisingleton" => (Kind::Singleton, true, false),
            "singletons" => (Kind::Singleton, false, true),
            "apisingletons" => (Kind::Singleton, true, true),
            _ => return None,
        };
        let declared: Vec<(Text, Text)> = if many {
            self.keyed(named(arguments, 0, "resources")?)?
                .into_iter()
                .map(|(name, controller)| return (name, self.text(controller)))
                .collect()
        } else {
            vec![(
                named(arguments, 0, "name").map_or(Text::Unknown, |name| return self.text(name)),
                named(arguments, 1, "controller")
                    .map_or(Text::Unknown, |controller| return self.text(controller)),
            )]
        };
        let options = named(arguments, if many { 1 } else { 2 }, "options");
        return Some(
            declared
                .into_iter()
                .map(|(name, controller)| {
                    let mut resource = Resource {
                        kind,
                        name,
                        controller,
                        only: None,
                        except: None,
                        names: Names::Default,
                        prefix: registrar.name.clone(),
                        middleware: registrar.middleware.clone(),
                        excluded: registrar.excluded.clone(),
                        shallow: false,
                        creatable: false,
                        destroyable: false,
                    };
                    if api {
                        let only: &[&str] = match kind {
                            Kind::Resource => &API_RESOURCE_ACTIONS,
                            Kind::Singleton => &API_SINGLETON_ACTIONS,
                        };
                        resource.only = Some(
                            only.iter()
                                .map(|action| return Text::Known((*action).to_owned()))
                                .collect(),
                        );
                    }
                    if let Some(options) = options {
                        self.resource_options(&mut resource, options);
                    }
                    return resource;
                })
                .collect(),
        );
    }

    fn resource_options(&self, resource: &mut Resource, options: &Expression<'_>) {
        let Some(pairs) = self.keyed(options) else {
            resource.names = Names::Unknown;
            return;
        };
        for (key, value) in pairs {
            let Text::Known(key) = key else {
                resource.names = Names::Unknown;
                continue;
            };
            match key.as_str() {
                "only" => resource.only = Some(self.texts(value)),
                "except" => resource.except = Some(self.texts(value)),
                "names" => resource.names = self.names_option(value),
                "as" => resource.prefix = Some(self.text(value)),
                "middleware" => resource.middleware = self.texts(value),
                "excluded_middleware" => resource.excluded = self.texts(value),
                "shallow" => resource.shallow = true,
                "creatable" => resource.creatable = true,
                "destroyable" => resource.destroyable = true,
                _ => {}
            }
        }
    }

    fn names_option(&self, value: &Expression<'_>) -> Names {
        return match self.keyed(value) {
            Some(pairs) if !pairs.is_empty() => Names::Each(
                pairs
                    .into_iter()
                    .map(|(action, name)| return (action, self.text(name)))
                    .collect(),
            ),
            Some(_) | None => Names::All(self.text(value)),
        };
    }

    fn modify_resource(&self, resource: &mut Resource, link: &Link<'_, '_>) -> bool {
        let first = values(link.arguments).first().copied();
        match link.method.as_str() {
            "only" => resource.only = Some(self.spread_texts(link.arguments)),
            "except" => resource.except = Some(self.spread_texts(link.arguments)),
            "names" => {
                resource.names =
                    first.map_or(Names::Unknown, |value| return self.names_option(value));
            }
            "name" => {
                let action = first.map_or(Text::Unknown, |value| return self.text(value));
                let name = values(link.arguments)
                    .get(1)
                    .map_or(Text::Unknown, |value| return self.text(value));
                match &mut resource.names {
                    Names::Each(each) => each.push((action, name)),
                    Names::Default => resource.names = Names::Each(vec![(action, name)]),
                    Names::All(_) | Names::Unknown => resource.names = Names::Unknown,
                }
            }
            "middleware" => resource.middleware = self.spread_texts(link.arguments),
            "withoutmiddleware" => resource.excluded.extend(self.spread_texts(link.arguments)),
            "shallow" => resource.shallow = true,
            "creatable" => resource.creatable = true,
            "destroyable" => resource.destroyable = true,
            "parameters"
            | "parameter"
            | "scoped"
            | "withtrashed"
            | "missing"
            | "where"
            | "metadata"
            | "middlewarefor"
            | "withoutmiddlewarefor"
            | "register" => {}
            _ => return false,
        }
        return true;
    }

    fn modify_route(&self, defined: &mut Defined, link: &Link<'_, '_>) -> bool {
        let first = values(link.arguments).first().copied();
        let text = || return first.map_or(Text::Unknown, |value| return self.text(value));
        match link.method.as_str() {
            "name" => defined.names.push(text()),
            "prefix" => defined.prefixes.push(text()),
            "domain" => defined.attributes.domain = Some(text()),
            "middleware" => defined
                .attributes
                .middleware
                .extend(self.spread_texts(link.arguments)),
            "withoutmiddleware" => {
                defined
                    .attributes
                    .excluded
                    .extend(self.spread_texts(link.arguments));
            }
            "where"
            | "wherenumber"
            | "wherealpha"
            | "wherealphanumeric"
            | "whereuuid"
            | "whereulid"
            | "wherein"
            | "can"
            | "withtrashed"
            | "scopebindings"
            | "withoutscopedbindings"
            | "missing"
            | "defaults"
            | "block"
            | "withoutblocking"
            | "lazy"
            | "setaction"
            | "fallback"
            | "metadata"
            | "middlewarefor" => {}
            _ => return false,
        }
        return true;
    }

    fn register(collecting: &mut Collecting, registration: Registration) {
        collecting.script.registered.push(Registered {
            class: collecting.class(),
            groups: collecting.groups.clone(),
            registration,
        });
    }

    fn statement(&self, expression: &Expression<'_>, collecting: &mut Collecting) {
        let mut links = Vec::new();
        if self.chain(expression, &mut links).is_none() {
            return;
        }
        let offset = expression.span().start.offset;
        let mut registrar = Group::default();
        let mut links = links.into_iter();
        while let Some(link) = links.next() {
            if link.method == "group" {
                let values = values(link.arguments);
                let (attributes, routes) = match values.as_slice() {
                    [routes] => (registrar, *routes),
                    [attributes, routes, ..] => (self.group_array(attributes), *routes),
                    [] => return,
                };
                Self::grouped(collecting, attributes, routes, offset);
                return;
            }
            if self.attribute(&mut registrar, &link.method, link.arguments) {
                continue;
            }
            if let Some(mut defined) = self.defined(&link.method, link.arguments, &registrar) {
                for link in links.by_ref() {
                    if !self.modify_route(&mut defined, &link) {
                        break;
                    }
                }
                Self::register(collecting, Registration::Route(defined));
                return;
            }
            if let Some(mut resources) = self.resources(&link.method, link.arguments, &registrar) {
                for link in links.by_ref() {
                    if !resources
                        .iter_mut()
                        .all(|resource| return self.modify_resource(resource, &link))
                    {
                        break;
                    }
                }
                for resource in resources {
                    Self::register(collecting, Registration::Resource(resource));
                }
                return;
            }
            return;
        }
    }

    fn grouped(
        collecting: &mut Collecting,
        attributes: Group,
        routes: &Expression<'_>,
        offset: u32,
    ) {
        let callbacks: Vec<&Expression<'_>> = elements(routes).map_or_else(
            || return vec![routes],
            |elements| {
                return elements
                    .iter()
                    .filter_map(|element| {
                        return match element {
                            ArrayElement::Value(value) => Some(value.value),
                            ArrayElement::KeyValue(_)
                            | ArrayElement::Variadic(_)
                            | ArrayElement::Missing(_) => None,
                        };
                    })
                    .collect();
            },
        );
        let mut loads_file = false;
        for callback in callbacks {
            if is_callback(callback) {
                collecting.pending.push((
                    callback.unparenthesized().span().start.offset,
                    attributes.clone(),
                ));
            } else {
                loads_file = true;
            }
        }
        if loads_file {
            collecting.context(offset, Some(attributes));
        }
    }

    fn with_routing(&self, call: &MethodCall<'_>, collecting: &mut Collecting) {
        let offset = call.span().start.offset;
        let arguments = &call.argument_list;
        let api_prefix = named(arguments, 7, "apiPrefix").map_or_else(
            || return Text::Known(API_PREFIX.to_owned()),
            |prefix| return self.text(prefix),
        );
        let web = Group {
            middleware: vec![Text::Known(WEB_GROUP.to_owned())],
            ..Group::default()
        };
        let api = Group {
            prefix: Some(api_prefix),
            middleware: vec![Text::Known(API_GROUP.to_owned())],
            ..Group::default()
        };
        for (position, name, group) in [
            (1, "web", Some(web)),
            (2, "api", Some(api)),
            (3, "commands", None),
            (4, "channels", None),
        ] {
            let Some(loaded) = named(arguments, position, name) else {
                continue;
            };
            let files: Vec<Option<String>> = elements(loaded).map_or_else(
                || return vec![file_name(loaded)],
                |elements| {
                    return elements
                        .iter()
                        .filter_map(|element| {
                            return match element {
                                ArrayElement::Value(value) => Some(file_name(value.value)),
                                ArrayElement::KeyValue(pair) => Some(file_name(pair.value)),
                                ArrayElement::Variadic(_) | ArrayElement::Missing(_) => None,
                            };
                        })
                        .collect();
                },
            );
            for file in files {
                collecting.hinted(offset, group.clone(), file);
            }
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_program(&self, _: &'ast Program<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(None);
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        let name = String::from_utf8_lossy(self.names.get(&class.name)).into_owned();
        collecting.classes.push(Some(name));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(None);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(None);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_statement_expression(
        &self,
        statement: &'ast ExpressionStatement<'arena>,
        collecting: &mut Collecting,
    ) {
        self.statement(statement.expression, collecting);
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.enter_callback(closure.span().start.offset);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.leave_callback();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.enter_callback(arrow.span().start.offset);
        self.statement(arrow.expression, collecting);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.leave_callback();
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let method = lower(method.value);
        match method.as_str() {
            "withrouting" => self.with_routing(call, collecting),
            "loadroutesfrom" => collecting.context(call.span().start.offset, None),
            _ => {}
        }
    }

    fn walk_in_include_construct(
        &self,
        construct: &'ast IncludeConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.context(construct.span().start.offset, None);
    }

    fn walk_in_include_once_construct(
        &self,
        construct: &'ast IncludeOnceConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.context(construct.span().start.offset, None);
    }

    fn walk_in_require_construct(
        &self,
        construct: &'ast RequireConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.context(construct.span().start.offset, None);
    }

    fn walk_in_require_once_construct(
        &self,
        construct: &'ast RequireOnceConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.context(construct.span().start.offset, None);
    }
}
