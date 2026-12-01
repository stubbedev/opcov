use std::collections::BTreeSet;
use std::sync::OnceLock;

use aho_corasick::AhoCorasick;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    AnonymousClass, ArgumentList, ArrowFunction, Assignment, AssignmentOperator, Call, Class,
    ClassLikeMemberSelector, Closure, Enum, Expression, Foreach, ForeachTarget, Function,
    FunctionCall, FunctionLikeParameterList, IncludeConstruct, IncludeOnceConstruct, Interface,
    MethodCall, Modifier, NullSafeMethodCall, Program, RequireConstruct, RequireOnceConstruct,
    StaticMethodCall, Trait, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use super::location::{
    FILE_FACADE, Location, Owner, Reader, argument, is_callable, is_filesystem, is_migrator, lower,
    text,
};
use crate::members::Lines;
use crate::syntax::{ServiceBindings, ViewService, argument_value, is_this, view_service};

const ROUTE_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\Route";
const ROUTER_VARIABLE: &[u8] = b"$router";
const COLLECT: &[u8] = b"collect";
const TRIGGERS: [&str; 19] = [
    "require",
    "include",
    "group",
    "loadroutesfrom",
    "loadmigrationsfrom",
    "loadviewsfrom",
    "withrouting",
    "withbroadcasting",
    "withcommands",
    "addcommandroutepaths",
    "requireonce",
    "getrequire",
    "migrator",
    "addnamespace",
    "prependnamespace",
    "addlocation",
    "prependlocation",
    "anonymouscomponentpath",
    "setpaths",
];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Enclosing {
    pub(super) name: String,
    pub(super) parent: Option<String>,
    pub(super) abstract_class: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Loading {
    Certain,
    Possible,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Loaded {
    Scripts,
    Views { namespace: Location },
    ViewNamespace { namespace: Location },
    ViewLocation,
    AnonymousComponents { prefix: Location },
    LivewireViews { namespace: Location },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Inclusion {
    pub(crate) line: u32,
    pub(crate) loading: Loading,
    pub(super) enclosing: Option<Enclosing>,
    pub(super) method: Option<String>,
    pub(super) within: Option<String>,
    pub(super) location: Location,
    pub(super) loaded: Loaded,
}

impl Inclusion {
    pub(crate) fn takes_arguments(&self) -> bool {
        return self.location.takes_arguments();
    }

    pub(crate) fn method(&self) -> Option<&str> {
        return self.method.as_deref();
    }

    pub(crate) fn names_class(&self, class: &str) -> bool {
        let named = |candidate: &str| return candidate.eq_ignore_ascii_case(class);
        return self.enclosing.as_ref().is_some_and(|enclosing| {
            return named(&enclosing.name) || enclosing.parent.as_deref().is_some_and(named);
        }) || self.location.names_class(class);
    }

    pub(crate) fn lists(&self) -> bool {
        return self.location.lists();
    }

    pub(crate) fn enclosing_class(&self) -> Option<&str> {
        return self
            .enclosing
            .as_ref()
            .map(|enclosing| return enclosing.name.as_str());
    }

    pub(crate) fn in_abstract_class(&self) -> bool {
        return self
            .enclosing
            .as_ref()
            .is_some_and(|enclosing| return enclosing.abstract_class);
    }

    pub(crate) const fn views(&self) -> bool {
        return !matches!(self.loaded, Loaded::Scripts);
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Receiver {
    Class(Owner),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct CallSite {
    pub(crate) line: u32,
    pub(super) caller: Option<Enclosing>,
    pub(super) receiver: Receiver,
    pub(super) method: String,
    pub(super) arguments: Vec<(Option<String>, Location)>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Loads {
    pub(crate) inclusions: Vec<Inclusion>,
    pub(crate) calls: Vec<CallSite>,
}

struct Scope {
    method: Option<String>,
    mark: usize,
}

#[derive(Default)]
struct Collecting {
    classes: Vec<Option<Enclosing>>,
    bound: Vec<(Vec<u8>, Location)>,
    scopes: Vec<Scope>,
    loops: Vec<usize>,
    callbacks: Vec<(u32, Location)>,
    services: ServiceBindings,
    found: Loads,
}

impl Collecting {
    fn enter(
        &mut self,
        method: Option<String>,
        parameters: &FunctionLikeParameterList<'_>,
        offset: u32,
    ) {
        let mark = self.bound.len();
        let iterated = self
            .callbacks
            .iter()
            .rev()
            .find(|(at, _)| return *at == offset)
            .map(|(_, iterated)| return iterated.clone());
        for (position, parameter) in parameters.parameters.iter().enumerate() {
            let bound = match (&method, parameter.ellipsis, position, &iterated) {
                (Some(_), None, _, _) => Location::Parameter {
                    position,
                    name: text(
                        parameter
                            .variable
                            .name
                            .strip_prefix(b"$")
                            .unwrap_or_default(),
                    ),
                },
                (None, None, 0, Some(iterated)) => iterated.clone(),
                _ => Location::Unknown,
            };
            self.bound.push((parameter.variable.name.to_vec(), bound));
        }
        self.scopes.push(Scope { method, mark });
    }

    fn leave(&mut self) {
        if let Some(scope) = self.scopes.pop() {
            self.bound.truncate(scope.mark);
        }
    }

    fn method(&self) -> Option<String> {
        return self
            .scopes
            .iter()
            .rev()
            .find_map(|scope| return scope.method.clone());
    }

    fn enclosing(&self) -> Option<Enclosing> {
        return self.classes.last().cloned().flatten();
    }
}

struct Collector<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
    lines: &'c Lines,
    methods: &'c BTreeSet<String>,
}

impl Collector<'_, '_> {
    const fn reader<'r>(&'r self, collecting: &'r Collecting) -> Reader<'r, 'r> {
        return Reader {
            names: self.names,
            bound: collecting.bound.as_slice(),
        };
    }

    fn record(
        &self,
        collecting: &mut Collecting,
        loading: Loading,
        location: Location,
        loaded: Loaded,
        offset: u32,
    ) {
        let within = collecting.method();
        let method = location
            .takes_arguments()
            .then(|| return within.clone())
            .flatten();
        collecting.found.inclusions.push(Inclusion {
            line: self.lines.line(offset),
            loading,
            enclosing: collecting.enclosing(),
            method,
            within: within.map(|within| return within.to_ascii_lowercase()),
            location,
            loaded,
        });
    }

    fn script(
        &self,
        collecting: &mut Collecting,
        loading: Loading,
        expression: &Expression<'_>,
        offset: u32,
    ) {
        if is_callable(expression) {
            return;
        }
        let location = self.reader(collecting).location(expression);
        self.record(collecting, loading, location, Loaded::Scripts, offset);
    }

    fn routed(&self, object: &Expression<'_>) -> bool {
        return match object.unparenthesized() {
            Expression::Call(Call::Method(call)) => self.routed(call.object),
            Expression::Call(Call::NullSafeMethod(call)) => self.routed(call.object),
            Expression::Call(Call::StaticMethod(call)) => self.is_route_facade(call.class),
            Expression::Variable(Variable::Direct(variable)) => variable.name == ROUTER_VARIABLE,
            _ => false,
        };
    }

    fn is_route_facade(&self, class: &Expression<'_>) -> bool {
        let Expression::Identifier(identifier) = class else {
            return false;
        };
        return self
            .names
            .get(identifier)
            .eq_ignore_ascii_case(ROUTE_FACADE);
    }

    fn group(
        &self,
        collecting: &mut Collecting,
        list: &ArgumentList<'_>,
        routed: bool,
        offset: u32,
    ) {
        let Some(loaded) = list.arguments.last() else {
            return;
        };
        let loading = if routed {
            Loading::Certain
        } else {
            Loading::Possible
        };
        self.script(collecting, loading, argument_value(loaded), offset);
    }

    fn required(&self, collecting: &mut Collecting, list: &ArgumentList<'_>, offset: u32) {
        if let Some(path) = argument(list, 0, "path") {
            self.script(collecting, Loading::Certain, path, offset);
        }
    }

    fn call_site(
        &self,
        collecting: &mut Collecting,
        receiver: Receiver,
        method: &[u8],
        list: &ArgumentList<'_>,
        offset: u32,
    ) {
        let name = lower(method);
        if !self.methods.contains(&name) {
            return;
        }
        let reader = self.reader(collecting);
        let arguments = list
            .arguments
            .iter()
            .zip(reader.arguments(list))
            .map(|(argument, location)| {
                let named = match argument {
                    mago_syntax::cst::Argument::Named(named) => Some(text(named.name.value)),
                    mago_syntax::cst::Argument::Positional(_) => None,
                };
                return (named, location);
            })
            .collect();
        collecting.found.calls.push(CallSite {
            line: self.lines.line(offset),
            caller: collecting.enclosing(),
            receiver,
            method: name,
            arguments,
        });
    }

    fn iterated_by(
        &self,
        collecting: &mut Collecting,
        callback: &Expression<'_>,
        iterated: &Expression<'_>,
    ) {
        if !is_callable(callback) {
            return;
        }
        let location = self.reader(collecting).location(iterated);
        collecting
            .callbacks
            .push((callback.unparenthesized().span().start.offset, location));
    }

    fn call(
        &self,
        collecting: &mut Collecting,
        object: &Expression<'_>,
        method: &ClassLikeMemberSelector<'_>,
        list: &ArgumentList<'_>,
        offset: u32,
    ) {
        let ClassLikeMemberSelector::Identifier(method) = method else {
            return;
        };
        let receiver = if is_this(object) {
            Receiver::Class(Owner::Late)
        } else {
            Receiver::Unknown
        };
        self.call_site(collecting, receiver, method.value, list, offset);
        let name = lower(method.value);
        if let Some(service) = collecting.services.service(self.names, object) {
            self.view_registration(collecting, service, &name, list, offset);
        }
        collecting
            .services
            .resolving(self.names, method.value, list);
        if matches!(name.as_str(), "each" | "map")
            && let Expression::Call(Call::Function(collected)) = object.unparenthesized()
            && let Expression::Identifier(function) = collected.function
            && function.value().eq_ignore_ascii_case(COLLECT)
            && let (Some(iterated), Some(callback)) = (
                argument(&collected.argument_list, 0, "value"),
                argument(list, 0, "callback"),
            )
        {
            self.iterated_by(collecting, callback, iterated);
        }
        let wanted: &[(usize, &str)] = match name.as_str() {
            "group" => return self.group(collecting, list, self.routed(object), offset),
            "requireonce" | "getrequire" => return self.required(collecting, list, offset),
            "require" if is_filesystem(self.names, object) => {
                return self.required(collecting, list, offset);
            }
            "path" if is_migrator(self.names, object) => {
                if let Some(path) = argument(list, 0, "path") {
                    let location =
                        Location::Migrations(Box::new(self.reader(collecting).location(path)));
                    self.record(
                        collecting,
                        Loading::Certain,
                        location,
                        Loaded::Scripts,
                        offset,
                    );
                }
                return;
            }
            "loadmigrationsfrom" => {
                if let Some(paths) = argument(list, 0, "paths") {
                    let location =
                        Location::Migrations(Box::new(self.reader(collecting).location(paths)));
                    self.record(
                        collecting,
                        Loading::Certain,
                        location,
                        Loaded::Scripts,
                        offset,
                    );
                }
                return;
            }
            "loadviewsfrom" => {
                if let Some(path) = argument(list, 0, "path") {
                    let reader = self.reader(collecting);
                    let location = reader.location(path);
                    let namespace =
                        argument(list, 1, "namespace").map_or(Location::Unknown, |namespace| {
                            return reader.location(namespace);
                        });
                    self.record(
                        collecting,
                        Loading::Certain,
                        location,
                        Loaded::Views { namespace },
                        offset,
                    );
                }
                return;
            }
            "loadroutesfrom" => &[(0, "path")],
            "withbroadcasting" => &[(0, "channels")],
            "withcommands" => &[(0, "commands")],
            "addcommandroutepaths" => &[(0, "paths")],
            "withrouting" => &[(1, "web"), (2, "api"), (3, "commands"), (4, "channels")],
            _ => return,
        };
        for (position, name) in wanted {
            if let Some(value) = argument(list, *position, name) {
                self.script(collecting, Loading::Certain, value, offset);
            }
        }
    }

    fn view_registration(
        &self,
        collecting: &mut Collecting,
        service: ViewService,
        method: &str,
        list: &ArgumentList<'_>,
        offset: u32,
    ) {
        let reader = self.reader(collecting);
        let located = |position: usize, name: &str| {
            return argument(list, position, name)
                .map_or(Location::Unknown, |value| return reader.location(value));
        };
        let registered = match (service, method) {
            (
                ViewService::Factory | ViewService::Finder,
                "addnamespace" | "prependnamespace" | "replacenamespace",
            ) => argument(list, 1, "hints").map(|hints| {
                return (
                    reader.location(hints),
                    Loaded::ViewNamespace {
                        namespace: located(0, "namespace"),
                    },
                );
            }),
            (ViewService::Factory | ViewService::Finder, "addlocation" | "prependlocation") => {
                argument(list, 0, "location")
                    .map(|location| return (reader.location(location), Loaded::ViewLocation))
            }
            (ViewService::Finder, "setpaths") => argument(list, 0, "paths")
                .map(|paths| return (reader.location(paths), Loaded::ViewLocation)),
            (ViewService::Blade, "anonymouscomponentpath") => {
                argument(list, 0, "path").map(|path| {
                    return (
                        reader.location(path),
                        Loaded::AnonymousComponents {
                            prefix: located(1, "prefix"),
                        },
                    );
                })
            }
            (ViewService::Livewire, "addlocation") => argument(list, 0, "viewPath").map(|path| {
                return (
                    reader.location(path),
                    Loaded::LivewireViews {
                        namespace: Location::Unknown,
                    },
                );
            }),
            (ViewService::Livewire, "addnamespace") => argument(list, 1, "viewPath").map(|path| {
                return (
                    reader.location(path),
                    Loaded::LivewireViews {
                        namespace: located(0, "namespace"),
                    },
                );
            }),
            _ => None,
        };
        if let Some((location, loaded)) = registered {
            self.record(collecting, Loading::Certain, location, loaded, offset);
        }
    }

    fn enter_class(&self, collecting: &mut Collecting, class: &Class<'_>) {
        let parent = class
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map(|parent| return text(self.names.get(parent)));
        collecting.classes.push(Some(Enclosing {
            name: text(self.names.get(&class.name)),
            parent,
            abstract_class: class.modifiers.iter().any(Modifier::is_abstract),
        }));
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        self.enter_class(collecting, class);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, declared: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(Some(Enclosing {
            name: text(self.names.get(&declared.name)),
            parent: None,
            abstract_class: false,
        }));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_interface(&self, declared: &'ast Interface<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(Some(Enclosing {
            name: text(self.names.get(&declared.name)),
            parent: None,
            abstract_class: false,
        }));
    }

    fn walk_out_interface(&self, _: &'ast Interface<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(None);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_method(
        &self,
        method: &'ast mago_syntax::cst::Method<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.enter(
            Some(text(method.name.value)),
            &method.parameter_list,
            method.span().start.offset,
        );
        collecting.services.enter(
            self.names,
            method.span().start.offset,
            &method.parameter_list,
        );
    }

    fn walk_out_method(
        &self,
        _: &'ast mago_syntax::cst::Method<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.leave();
        collecting.services.leave();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.enter(None, &function.parameter_list, function.span().start.offset);
        collecting.services.enter(
            self.names,
            function.span().start.offset,
            &function.parameter_list,
        );
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.leave();
        collecting.services.leave();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.enter(None, &closure.parameter_list, closure.span().start.offset);
        collecting.services.enter(
            self.names,
            closure.span().start.offset,
            &closure.parameter_list,
        );
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.leave();
        collecting.services.leave();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.enter(None, &arrow.parameter_list, arrow.span().start.offset);
        collecting
            .services
            .enter(self.names, arrow.span().start.offset, &arrow.parameter_list);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.leave();
        collecting.services.leave();
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        collecting: &mut Collecting,
    ) {
        if !matches!(assignment.operator, AssignmentOperator::Assign(_)) {
            return;
        }
        let Expression::Variable(Variable::Direct(variable)) = assignment.lhs else {
            return;
        };
        let location = self.reader(collecting).location(assignment.rhs);
        collecting.bound.push((variable.name.to_vec(), location));
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, collecting: &mut Collecting) {
        collecting.loops.push(collecting.bound.len());
        let value = match &foreach.target {
            ForeachTarget::Value(target) => target.value,
            ForeachTarget::KeyValue(target) => target.value,
        };
        if let Expression::Variable(Variable::Direct(variable)) = value {
            let location = self.reader(collecting).location(foreach.expression);
            collecting.bound.push((variable.name.to_vec(), location));
        }
    }

    fn walk_out_foreach(&self, _: &'ast Foreach<'arena>, collecting: &mut Collecting) {
        if let Some(mark) = collecting.loops.pop() {
            collecting.bound.truncate(mark);
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, collecting: &mut Collecting) {
        let Expression::Identifier(function) = call.function else {
            return;
        };
        let list = &call.argument_list;
        let name = function.value();
        let (callback, iterated) = if name.eq_ignore_ascii_case(b"array_map") {
            (argument(list, 0, "callback"), argument(list, 1, "array"))
        } else if name.eq_ignore_ascii_case(b"array_walk") {
            (argument(list, 1, "callback"), argument(list, 0, "array"))
        } else {
            return;
        };
        if let (Some(callback), Some(iterated)) = (callback, iterated) {
            self.iterated_by(collecting, callback, iterated);
        }
    }

    fn walk_in_include_construct(
        &self,
        construct: &'ast IncludeConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.script(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_include_once_construct(
        &self,
        construct: &'ast IncludeOnceConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.script(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_require_construct(
        &self,
        construct: &'ast RequireConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.script(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_require_once_construct(
        &self,
        construct: &'ast RequireOnceConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.script(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        let offset = call.span().start.offset;
        self.call(
            collecting,
            call.object,
            &call.method,
            &call.argument_list,
            offset,
        );
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = call.span().start.offset;
        self.call(
            collecting,
            call.object,
            &call.method,
            &call.argument_list,
            offset,
        );
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let offset = call.span().start.offset;
        let list = &call.argument_list;
        if let Some(owner) = self.reader(collecting).class(call.class) {
            self.call_site(
                collecting,
                Receiver::Class(owner),
                method.value,
                list,
                offset,
            );
        }
        let name = lower(method.value);
        if name == "group" {
            let routed = self.is_route_facade(call.class);
            self.group(collecting, list, routed, offset);
        }
        let file_facade = matches!(call.class, Expression::Identifier(class) if self.names.get(class).eq_ignore_ascii_case(FILE_FACADE));
        if file_facade && matches!(name.as_str(), "requireonce" | "getrequire" | "require") {
            self.required(collecting, list, offset);
        }
        if let Some(service) = view_service(self.names, call.class) {
            self.view_registration(collecting, service, &name, list, offset);
        }
    }
}

pub(crate) fn may_include(contents: &[u8]) -> bool {
    static SEARCHED: OnceLock<Option<AhoCorasick>> = OnceLock::new();
    return SEARCHED
        .get_or_init(|| {
            return AhoCorasick::builder()
                .ascii_case_insensitive(true)
                .build(TRIGGERS)
                .ok();
        })
        .as_ref()
        .is_none_or(|triggers| return triggers.is_match(contents));
}

fn collected(
    file: &File,
    program: &Program<'_>,
    names: &ResolvedNames<'_>,
    methods: &BTreeSet<String>,
) -> Loads {
    let lines = Lines::of(file.contents.as_ref());
    let mut collecting = Collecting::default();
    Collector {
        names,
        lines: &lines,
        methods,
    }
    .walk_program(program, &mut collecting);
    return collecting.found;
}

pub(crate) fn loads(file: &File, program: &Program<'_>, names: &ResolvedNames<'_>) -> Loads {
    return collected(file, program, names, &BTreeSet::new());
}

pub(crate) fn calls(
    file: &File,
    program: &Program<'_>,
    names: &ResolvedNames<'_>,
    methods: &BTreeSet<String>,
) -> Vec<CallSite> {
    return collected(file, program, names, methods).calls;
}
