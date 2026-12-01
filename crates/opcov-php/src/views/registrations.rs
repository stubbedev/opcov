use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    ArgumentList, ArrayElement, ArrowFunction, Binary, BinaryOperator, Call, Class,
    ClassLikeMemberSelector, Closure, CompositeString, Enum, Expression, FunctionLikeParameterList,
    Method, MethodCall, Program, Return, Statement, StaticMethodCall, StringPart, Trait,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::blade::{Directives, EchoFormat, Handler, InvalidDirective, Piece, Stringables};
use crate::syntax::{
    ServiceBindings, ViewService, class_callback, class_or_string, is_this, string_literal,
    view_service,
};

const VIEW: &[u8] = b"Illuminate\\Support\\Facades\\View";
const RENDER: &[u8] = b"render";
const VIEW_FUNCTION: &[u8] = b"view";
const LAYOUTS: [&str; 2] = ["layout", "extends"];
const COMPOSE: &str = "compose";
const CREATE: &str = "create";

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Part {
    Text(String),
    Expression,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Body {
    Template(Vec<Part>),
    Opaque,
}

impl Body {
    fn handler(&self) -> Handler {
        return match self {
            Self::Template(parts) => Handler::Template(
                parts
                    .iter()
                    .map(|part| {
                        return match part {
                            Part::Text(text) => Piece::Text(text.clone()),
                            Part::Expression => Piece::Expression,
                        };
                    })
                    .collect(),
            ),
            Self::Opaque => Handler::Opaque,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum BladeCall {
    Component {
        class: String,
        alias: Option<String>,
        prefix: String,
    },
    ComponentNamespace {
        namespace: String,
        prefix: String,
    },
    AnonymousNamespace {
        directory: String,
        prefix: Option<String>,
    },
    Directive {
        name: String,
        body: Body,
    },
    Condition(String),
    AliasComponent {
        path: String,
        alias: Option<String>,
    },
    AliasInclude {
        path: String,
        alias: Option<String>,
    },
    Stringable,
    DoubleEncoding(bool),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum ViewEvent {
    Composing,
    Creating,
}

impl ViewEvent {
    const fn method(self) -> &'static str {
        return match self {
            Self::Composing => COMPOSE,
            Self::Creating => CREATE,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Callback {
    Class { class: String, method: String },
    Closure,
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Composer {
    pub(crate) event: ViewEvent,
    pub(crate) views: Option<Vec<String>>,
    pub(crate) callback: Callback,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum LivewireCall {
    Component {
        name: Option<String>,
        class: String,
    },
    Location {
        namespace: Option<String>,
        class_namespace: String,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Render {
    pub(crate) class: String,
    pub(crate) views: Vec<String>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct ViewHooks {
    blade: Vec<BladeCall>,
    composers: Vec<Composer>,
    livewire: Vec<LivewireCall>,
    renders: Vec<Render>,
}

impl ViewHooks {
    pub(crate) fn extend(&mut self, other: Self) {
        self.blade.extend(other.blade);
        self.composers.extend(other.composers);
        self.livewire.extend(other.livewire);
        self.renders.extend(other.renders);
    }

    pub(crate) fn blade(&self) -> &[BladeCall] {
        return &self.blade;
    }

    pub(crate) fn composers(&self) -> &[Composer] {
        return &self.composers;
    }

    pub(crate) fn livewire(&self) -> &[LivewireCall] {
        return &self.livewire;
    }

    pub(crate) fn renders(&self) -> &[Render] {
        return &self.renders;
    }

    pub(crate) fn directives(&self) -> (Directives, Vec<InvalidDirective>) {
        let mut directives = Directives::default();
        let mut invalid = Vec::new();
        for call in &self.blade {
            let registered = match call {
                BladeCall::Directive { name, body } => directives.directive(name, body.handler()),
                BladeCall::Condition(name) => directives.condition(name),
                BladeCall::AliasComponent { path, alias } => {
                    directives.alias_component(path, alias.as_deref())
                }
                BladeCall::AliasInclude { path, alias } => {
                    directives.alias_include(path, alias.as_deref())
                }
                BladeCall::Component { .. }
                | BladeCall::ComponentNamespace { .. }
                | BladeCall::AnonymousNamespace { .. }
                | BladeCall::Stringable
                | BladeCall::DoubleEncoding(_) => Ok(()),
            };
            if let Err(error) = registered {
                invalid.push(error);
            }
        }
        return (directives, invalid);
    }

    pub(crate) fn echo(&self) -> EchoFormat {
        return self
            .blade
            .iter()
            .rev()
            .find_map(|call| {
                return match call {
                    BladeCall::DoubleEncoding(true) => Some(EchoFormat::DoubleEncoded),
                    BladeCall::DoubleEncoding(false) => Some(EchoFormat::NotDoubleEncoded),
                    _ => None,
                };
            })
            .unwrap_or_default();
    }

    pub(crate) fn stringables(&self) -> Stringables {
        return if self
            .blade
            .iter()
            .any(|call| return matches!(call, BladeCall::Stringable))
        {
            Stringables::Registered
        } else {
            Stringables::Absent
        };
    }
}

#[derive(Default)]
struct Collecting {
    hooks: ViewHooks,
    classes: Vec<Option<String>>,
    rendering: Vec<bool>,
    services: ServiceBindings,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn argument<'a, 'arena>(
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
                mago_syntax::cst::Argument::Named(named) if named.name.value == name.as_bytes() => {
                    Some(named.value)
                }
                mago_syntax::cst::Argument::Positional(positional) if at == position => {
                    Some(positional.value)
                }
                mago_syntax::cst::Argument::Named(_)
                | mago_syntax::cst::Argument::Positional(_) => None,
            };
        });
}

fn elements<'e, 'arena>(expression: &'e Expression<'arena>) -> Option<&'e [ArrayElement<'arena>]> {
    return match expression.unparenthesized() {
        Expression::Array(array) => Some(array.elements.as_slice()),
        Expression::LegacyArray(array) => Some(array.elements.as_slice()),
        _ => None,
    };
}

fn strings(expression: &Expression<'_>) -> Option<Vec<String>> {
    let Some(elements) = elements(expression) else {
        return string_literal(expression.unparenthesized()).map(|single| return vec![single]);
    };
    return elements
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::Value(value) => string_literal(value.value.unparenthesized()),
                ArrayElement::KeyValue(_)
                | ArrayElement::Variadic(_)
                | ArrayElement::Missing(_) => None,
            };
        })
        .collect();
}

struct Dynamic;

fn optional_text(
    list: &ArgumentList<'_>,
    position: usize,
    name: &str,
) -> Result<Option<String>, Dynamic> {
    return match argument(list, position, name).map(Expression::unparenthesized) {
        None | Some(Expression::Literal(mago_syntax::cst::Literal::Null(_))) => Ok(None),
        Some(value) => string_literal(value).map(Some).ok_or(Dynamic),
    };
}

fn optional_name(
    names: &ResolvedNames<'_>,
    list: &ArgumentList<'_>,
    position: usize,
    name: &str,
) -> Result<Option<String>, Dynamic> {
    return match argument(list, position, name).map(Expression::unparenthesized) {
        None | Some(Expression::Literal(mago_syntax::cst::Literal::Null(_))) => Ok(None),
        Some(value) => class_or_string(names, value).map(Some).ok_or(Dynamic),
    };
}

fn parameter(parameters: &FunctionLikeParameterList<'_>) -> Option<Vec<u8>> {
    return parameters
        .parameters
        .first()
        .map(|parameter| return parameter.variable.name.to_vec());
}

fn template_parts(
    expression: &Expression<'_>,
    parameter: Option<&[u8]>,
    parts: &mut Vec<Part>,
) -> bool {
    let is_parameter = |inner: &Expression<'_>| {
        return matches!(
            inner.unparenthesized(),
            Expression::Variable(mago_syntax::cst::Variable::Direct(variable))
                if Some(variable.name) == parameter
        );
    };
    return match expression.unparenthesized() {
        Expression::Literal(mago_syntax::cst::Literal::String(_)) => {
            string_literal(expression.unparenthesized()).is_some_and(|literal| {
                parts.push(Part::Text(literal));
                return true;
            })
        }
        Expression::CompositeString(CompositeString::Interpolated(string)) => {
            string.parts.iter().all(|part| {
                return match part {
                    StringPart::Literal(literal) => literal.value.is_some_and(|value| {
                        parts.push(Part::Text(text(value)));
                        return true;
                    }),
                    StringPart::Expression(inner) if is_parameter(inner) => {
                        parts.push(Part::Expression);
                        true
                    }
                    StringPart::BracedExpression(braced) if is_parameter(braced.expression) => {
                        parts.push(Part::Expression);
                        true
                    }
                    StringPart::Expression(_) | StringPart::BracedExpression(_) => false,
                };
            })
        }
        Expression::Binary(Binary {
            lhs,
            operator: BinaryOperator::StringConcat(_),
            rhs,
        }) => template_parts(lhs, parameter, parts) && template_parts(rhs, parameter, parts),
        inner if is_parameter(inner) => {
            parts.push(Part::Expression);
            true
        }
        _ => false,
    };
}

fn template(expression: &Expression<'_>, parameter: Option<&[u8]>) -> Body {
    let mut parts = Vec::new();
    if !template_parts(expression, parameter, &mut parts) {
        return Body::Opaque;
    }
    let mut merged: Vec<Part> = Vec::with_capacity(parts.len());
    for part in parts {
        match (merged.last_mut(), part) {
            (Some(Part::Text(previous)), Part::Text(next)) => previous.push_str(&next),
            (_, part) => merged.push(part),
        }
    }
    return Body::Template(merged);
}

fn handler(expression: &Expression<'_>) -> Body {
    return match expression.unparenthesized() {
        Expression::Closure(Closure {
            parameter_list,
            body,
            ..
        }) => {
            let [
                Statement::Return(Return {
                    value: Some(value), ..
                }),
            ] = body.statements.as_slice()
            else {
                return Body::Opaque;
            };
            template(value, parameter(parameter_list).as_deref())
        }
        Expression::ArrowFunction(ArrowFunction {
            parameter_list,
            expression,
            ..
        }) => template(expression, parameter(parameter_list).as_deref()),
        _ => Body::Opaque,
    };
}

impl Collector<'_, '_> {
    fn callback(&self, expression: &Expression<'_>, event: ViewEvent) -> Callback {
        if matches!(
            expression.unparenthesized(),
            Expression::Closure(_) | Expression::ArrowFunction(_)
        ) {
            return Callback::Closure;
        }
        return class_or_string(self.names, expression.unparenthesized()).map_or(
            Callback::Unknown,
            |written| {
                let (class, method) = class_callback(&written)
                    .unwrap_or_else(|| return (written.trim_start_matches('\\'), event.method()));
                return Callback::Class {
                    class: class.to_owned(),
                    method: method.to_owned(),
                };
            },
        );
    }

    fn composer(&self, list: &ArgumentList<'_>, event: ViewEvent, collecting: &mut Collecting) {
        let (Some(views), Some(callback)) =
            (argument(list, 0, "views"), argument(list, 1, "callback"))
        else {
            return;
        };
        collecting.hooks.composers.push(Composer {
            event,
            views: strings(views),
            callback: self.callback(callback, event),
        });
    }

    fn composers(&self, list: &ArgumentList<'_>, collecting: &mut Collecting) {
        let event = ViewEvent::Composing;
        let Some(registered) = argument(list, 0, "composers").and_then(elements) else {
            return;
        };
        for element in registered {
            let ArrayElement::KeyValue(pair) = element else {
                continue;
            };
            collecting.hooks.composers.push(Composer {
                event,
                views: strings(pair.value),
                callback: self.callback(pair.key, event),
            });
        }
    }

    fn components(&self, components: &Expression<'_>, prefix: &str, collecting: &mut Collecting) {
        let Some(elements) = elements(components) else {
            return;
        };
        for element in elements {
            let (alias, class) = match element {
                ArrayElement::KeyValue(pair) => (
                    class_or_string(self.names, pair.key.unparenthesized()),
                    pair.value,
                ),
                ArrayElement::Value(value) => (None, value.value),
                ArrayElement::Variadic(_) | ArrayElement::Missing(_) => continue,
            };
            let Some(class) = class_or_string(self.names, class.unparenthesized()) else {
                continue;
            };
            let (class, alias) = match alias {
                Some(alias) if alias.contains('\\') => (alias, Some(class)),
                other => (class, other),
            };
            collecting.hooks.blade.push(BladeCall::Component {
                class,
                alias,
                prefix: prefix.to_owned(),
            });
        }
    }

    fn blade(&self, method: &str, list: &ArgumentList<'_>, collecting: &mut Collecting) {
        let named = |position: usize, name: &str| {
            return argument(list, position, name)
                .and_then(|value| return class_or_string(self.names, value.unparenthesized()));
        };
        let call = match method {
            "component" => named(0, "class").and_then(|class| {
                return Some(BladeCall::Component {
                    class,
                    alias: optional_name(self.names, list, 1, "alias").ok()?,
                    prefix: optional_text(list, 2, "prefix").ok()?.unwrap_or_default(),
                });
            }),
            "components" => {
                if let (Some(components), Some(prefix)) = (
                    argument(list, 0, "components"),
                    optional_text(list, 1, "prefix").ok(),
                ) {
                    self.components(components, &prefix.unwrap_or_default(), collecting);
                }
                None
            }
            "componentnamespace" => {
                named(0, "namespace")
                    .zip(named(1, "prefix"))
                    .map(|(namespace, prefix)| {
                        return BladeCall::ComponentNamespace { namespace, prefix };
                    })
            }
            "anonymouscomponentnamespace" => named(0, "directory").and_then(|directory| {
                return Some(BladeCall::AnonymousNamespace {
                    directory,
                    prefix: optional_text(list, 1, "prefix").ok()?,
                });
            }),
            "directive" => named(0, "name").map(|name| {
                return BladeCall::Directive {
                    name,
                    body: argument(list, 1, "handler").map_or(Body::Opaque, handler),
                };
            }),
            "if" => named(0, "name").map(BladeCall::Condition),
            "aliascomponent" => named(0, "path").and_then(|path| {
                return Some(BladeCall::AliasComponent {
                    path,
                    alias: optional_text(list, 1, "alias").ok()?,
                });
            }),
            "aliasinclude" | "include" => named(0, "path").and_then(|path| {
                return Some(BladeCall::AliasInclude {
                    path,
                    alias: optional_text(list, 1, "alias").ok()?,
                });
            }),
            "stringable" => Some(BladeCall::Stringable),
            "withdoubleencoding" => Some(BladeCall::DoubleEncoding(true)),
            "withoutdoubleencoding" => Some(BladeCall::DoubleEncoding(false)),
            _ => None,
        };
        collecting.hooks.blade.extend(call);
    }

    fn livewire(&self, method: &str, list: &ArgumentList<'_>, collecting: &mut Collecting) {
        let named = |position: usize, name: &str| {
            return argument(list, position, name)
                .and_then(|value| return class_or_string(self.names, value.unparenthesized()));
        };
        let call = match method {
            "component" | "addcomponent" => {
                let class_position = if method == "component" { 1 } else { 2 };
                match (named(0, "name"), named(class_position, "class")) {
                    (Some(name), Some(class)) => Some(LivewireCall::Component {
                        name: Some(name),
                        class,
                    }),
                    (Some(class), None) if list.arguments.len() == 1 => {
                        Some(LivewireCall::Component { name: None, class })
                    }
                    _ => None,
                }
            }
            "addlocation" => named(1, "classNamespace").map(|class_namespace| {
                return LivewireCall::Location {
                    namespace: None,
                    class_namespace,
                };
            }),
            "addnamespace" => named(0, "namespace").zip(named(2, "classNamespace")).map(
                |(namespace, class_namespace)| {
                    return LivewireCall::Location {
                        namespace: Some(namespace),
                        class_namespace,
                    };
                },
            ),
            _ => None,
        };
        collecting.hooks.livewire.extend(call);
    }

    fn rendered_views(&self, expression: &Expression<'_>, views: &mut Vec<String>) -> bool {
        return match expression.unparenthesized() {
            Expression::Literal(mago_syntax::cst::Literal::String(_)) => {
                views.extend(string_literal(expression.unparenthesized()));
                true
            }
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(function) = call.function else {
                    return false;
                };
                if !self.names.get(function).eq_ignore_ascii_case(VIEW_FUNCTION)
                    && !function.value().eq_ignore_ascii_case(VIEW_FUNCTION)
                {
                    return false;
                }
                argument(&call.argument_list, 0, "view")
                    .and_then(|view| return string_literal(view.unparenthesized()))
                    .is_some_and(|view| {
                        views.push(view);
                        return true;
                    })
            }
            Expression::Call(Call::StaticMethod(call)) => {
                let (Expression::Identifier(class), ClassLikeMemberSelector::Identifier(method)) =
                    (call.class, &call.method)
                else {
                    return false;
                };
                self.names.get(class).eq_ignore_ascii_case(VIEW)
                    && method.value.eq_ignore_ascii_case(b"make")
                    && argument(&call.argument_list, 0, "view")
                        .and_then(|view| return string_literal(view.unparenthesized()))
                        .is_some_and(|view| {
                            views.push(view);
                            return true;
                        })
            }
            Expression::Call(Call::Method(call)) => {
                if !self.rendered_views(call.object, views) {
                    return false;
                }
                if let ClassLikeMemberSelector::Identifier(method) = &call.method
                    && LAYOUTS
                        .iter()
                        .any(|layout| return method.value.eq_ignore_ascii_case(layout.as_bytes()))
                {
                    views.extend(
                        argument(&call.argument_list, 0, "view")
                            .and_then(|view| return string_literal(view.unparenthesized())),
                    );
                }
                true
            }
            _ => false,
        };
    }
}

impl Collector<'_, '_> {
    fn registered(
        &self,
        service: ViewService,
        method: &[u8],
        list: &ArgumentList<'_>,
        collecting: &mut Collecting,
    ) {
        let method = text(method).to_ascii_lowercase();
        match (service, method.as_str()) {
            (ViewService::Blade, _) => self.blade(&method, list, collecting),
            (ViewService::Factory, "composer") => {
                self.composer(list, ViewEvent::Composing, collecting);
            }
            (ViewService::Factory, "creator") => {
                self.composer(list, ViewEvent::Creating, collecting);
            }
            (ViewService::Factory, "composers") => self.composers(list, collecting),
            (ViewService::Livewire, _) => self.livewire(&method, list, collecting),
            (ViewService::Factory | ViewService::Finder, _) => {}
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_program(&self, _: &'ast Program<'arena>, collecting: &mut Collecting) {
        collecting.classes.clear();
        collecting.rendering.clear();
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(Some(text(
            self.names.resolve(&class.name).unwrap_or(class.name.value),
        )));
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

    fn walk_in_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting
            .rendering
            .push(method.name.value.eq_ignore_ascii_case(RENDER));
        collecting.services.enter(
            self.names,
            method.span().start.offset,
            &method.parameter_list,
        );
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.rendering.pop();
        collecting.services.leave();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.rendering.push(false);
        collecting.services.enter(
            self.names,
            closure.span().start.offset,
            &closure.parameter_list,
        );
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.rendering.pop();
        collecting.services.leave();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.rendering.push(false);
        collecting
            .services
            .enter(self.names, arrow.span().start.offset, &arrow.parameter_list);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.rendering.pop();
        collecting.services.leave();
    }

    fn walk_in_return(&self, returned: &'ast Return<'arena>, collecting: &mut Collecting) {
        let (Some(true), Some(Some(class)), Some(value)) = (
            collecting.rendering.last(),
            collecting.classes.last(),
            returned.value,
        ) else {
            return;
        };
        let mut views = Vec::new();
        if self.rendered_views(value, &mut views) && !views.is_empty() {
            let class = class.clone();
            collecting.hooks.renders.push(Render { class, views });
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let list = &call.argument_list;
        if let Some(service) = collecting.services.service(self.names, call.object) {
            self.registered(service, method.value, list, collecting);
            return;
        }
        collecting
            .services
            .resolving(self.names, method.value, list);
        if !is_this(call.object) || !method.value.eq_ignore_ascii_case(b"loadViewComponentsAs") {
            return;
        }
        if let (Ok(Some(prefix)), Some(components)) = (
            optional_text(list, 0, "prefix"),
            argument(list, 1, "components"),
        ) {
            self.components(components, &prefix, collecting);
        }
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        if let Some(service) = view_service(self.names, call.class) {
            self.registered(service, method.value, &call.argument_list, collecting);
        }
    }
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> ViewHooks {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.hooks;
}
