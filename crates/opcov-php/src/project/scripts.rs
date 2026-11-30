use std::collections::BTreeSet;
use std::io;
use std::path::{Component, Path, PathBuf};
use std::sync::OnceLock;

use aho_corasick::AhoCorasick;

use mago_allocator::LocalArena;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, ArrowFunction, BinaryOperator,
    Call, Class, ClassConstantAccess, ClassLikeConstantSelector, ClassLikeMember,
    ClassLikeMemberSelector, Closure, Enum, Expression, Foreach, ForeachTarget, Function,
    FunctionCall, FunctionLikeParameterList, IncludeConstruct, IncludeOnceConstruct, Interface,
    Literal, MagicConstant, Method, MethodBody, MethodCall, NullSafeMethodCall, Program,
    RequireConstruct, RequireOnceConstruct, Statement, StaticMethodCall, Trait, Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use super::{Overlaid, Project};
use crate::members::Lines;
use crate::syntax::{argument_value, string_literal};

pub(crate) const BOOTSTRAP: &str = "bootstrap/app.php";
const APPLICATION: &[u8] = b"Illuminate\\Foundation\\Application";
const ROUTE_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\Route";
const APP_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\App";
const ROUTER_VARIABLE: &[u8] = b"$router";
const CLASS_CONSTANT: &[u8] = b"class";
const DIRECTORY_SEPARATOR: &[u8] = b"DIRECTORY_SEPARATOR";
const SEPARATOR: char = '/';
const PROVIDERS: &str = "providers.php";
const BOOTSTRAP_DIRECTORY: &str = "bootstrap";
const LARAVEL_DIRECTORY: &str = ".laravel";
const TRIGGERS_WORDS: [&str; 8] = [
    "require",
    "include",
    "group",
    "loadroutesfrom",
    "withrouting",
    "withbroadcasting",
    "withcommands",
    "addcommandroutepaths",
];
const DEPTH: usize = 8;
const VALUES: usize = 256;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Root {
    Base,
    App,
    Config,
    Bootstrap,
    Database,
    Resources,
    Public,
    Storage,
    Lang,
}

impl Root {
    fn of_helper(name: &str) -> Option<Self> {
        return match name {
            "base_path" => Some(Self::Base),
            "app_path" => Some(Self::App),
            "config_path" => Some(Self::Config),
            "database_path" => Some(Self::Database),
            "resource_path" => Some(Self::Resources),
            "public_path" => Some(Self::Public),
            "storage_path" => Some(Self::Storage),
            "lang_path" => Some(Self::Lang),
            _ => None,
        };
    }

    fn of_method(name: &str) -> Option<Self> {
        return match name {
            "basepath" => Some(Self::Base),
            "configpath" => Some(Self::Config),
            "bootstrappath" => Some(Self::Bootstrap),
            "databasepath" => Some(Self::Database),
            "resourcepath" => Some(Self::Resources),
            "publicpath" => Some(Self::Public),
            "storagepath" => Some(Self::Storage),
            "langpath" => Some(Self::Lang),
            _ => None,
        };
    }

    const fn default_directory(self) -> &'static str {
        return match self {
            Self::Base => "",
            Self::App => "app",
            Self::Config => "config",
            Self::Bootstrap => BOOTSTRAP_DIRECTORY,
            Self::Database => "database",
            Self::Resources => "resources",
            Self::Public => "public",
            Self::Storage => "storage",
            Self::Lang => "lang",
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Owner {
    Named(String),
    Own,
    Parent,
    Late,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Location {
    Text(String),
    Directory,
    Joined(Vec<Self>),
    Paths(Vec<Self>),
    Parent { of: Box<Self>, levels: u32 },
    Under(Root),
    Formatted(Vec<Self>),
    Glob(Box<Self>),
    Each(Vec<Self>),
    Constant { class: Owner, name: String },
    Called { class: Owner, method: String },
    Parameter(usize),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Enclosing {
    name: String,
    parent: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Loading {
    Certain,
    Possible,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Inclusion {
    pub(crate) line: u32,
    pub(crate) loading: Loading,
    enclosing: Option<Enclosing>,
    method: Option<String>,
    location: Location,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct CallSite {
    pub(crate) line: u32,
    enclosing: Option<Enclosing>,
    class: Owner,
    method: String,
    arguments: Vec<Location>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Loads {
    pub(crate) inclusions: Vec<Inclusion>,
    pub(crate) calls: Vec<CallSite>,
}

impl CallSite {
    fn calls(&self, inclusion: &Inclusion) -> bool {
        let (Some(enclosing), Some(method)) = (&inclusion.enclosing, &inclusion.method) else {
            return false;
        };
        if !self.method.eq_ignore_ascii_case(method) {
            return false;
        }
        let same = |name: &str| {
            return name
                .trim_start_matches('\\')
                .eq_ignore_ascii_case(enclosing.name.trim_start_matches('\\'));
        };
        return match &self.class {
            Owner::Named(named) => same(named),
            Owner::Own | Owner::Late => self
                .enclosing
                .as_ref()
                .is_some_and(|caller| return same(&caller.name)),
            Owner::Parent => self
                .enclosing
                .as_ref()
                .and_then(|caller| return caller.parent.as_deref())
                .is_some_and(same),
        };
    }
}

impl Inclusion {
    pub(crate) fn takes_arguments(&self) -> bool {
        return self.location.takes_arguments();
    }

    pub(crate) fn names_class(&self, class: &str) -> bool {
        let named = |candidate: &str| return candidate.eq_ignore_ascii_case(class);
        return self.enclosing.as_ref().is_some_and(|enclosing| {
            return named(&enclosing.name) || enclosing.parent.as_deref().is_some_and(named);
        }) || self.location.names_class(class);
    }

    pub(crate) fn globs(&self) -> bool {
        return self.location.globs();
    }
}

impl Location {
    fn parts(&self) -> &[Self] {
        return match self {
            Self::Joined(parts)
            | Self::Paths(parts)
            | Self::Formatted(parts)
            | Self::Each(parts) => parts,
            Self::Parent { of, .. } | Self::Glob(of) => std::slice::from_ref(of.as_ref()),
            Self::Text(_)
            | Self::Directory
            | Self::Under(_)
            | Self::Constant { .. }
            | Self::Called { .. }
            | Self::Parameter(_)
            | Self::Unknown => &[],
        };
    }

    fn takes_arguments(&self) -> bool {
        return matches!(self, Self::Parameter(_))
            || self.parts().iter().any(Self::takes_arguments);
    }

    fn names_a_path(&self) -> bool {
        return match self {
            Self::Directory
            | Self::Under(_)
            | Self::Glob(_)
            | Self::Constant { .. }
            | Self::Called { .. } => true,
            Self::Text(text) => Path::new(text)
                .extension()
                .is_some_and(|extension| return extension == "php"),
            other => other.parts().iter().any(Self::names_a_path),
        };
    }

    fn names_class(&self, class: &str) -> bool {
        return match self {
            Self::Constant {
                class: Owner::Named(named),
                ..
            }
            | Self::Called {
                class: Owner::Named(named),
                ..
            } => named.eq_ignore_ascii_case(class),
            other => other
                .parts()
                .iter()
                .any(|part| return part.names_class(class)),
        };
    }

    fn globs(&self) -> bool {
        return matches!(self, Self::Glob(_)) || self.parts().iter().any(Self::globs);
    }
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn lower(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).to_ascii_lowercase();
}

fn local_name(written: &[u8]) -> String {
    let name = written
        .rsplit(|byte| return *byte == b'\\')
        .next()
        .unwrap_or(written);
    return lower(name);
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
                Argument::Named(named) if named.name.value == name.as_bytes() => Some(named.value),
                Argument::Positional(positional)
                    if at == position && positional.ellipsis.is_none() =>
                {
                    Some(positional.value)
                }
                Argument::Named(_) | Argument::Positional(_) => None,
            };
        });
}

const fn is_callable(expression: &Expression<'_>) -> bool {
    return matches!(
        expression.unparenthesized(),
        Expression::Closure(_) | Expression::ArrowFunction(_) | Expression::PartialApplication(_)
    );
}

struct Reader<'r, 'arena> {
    names: &'r ResolvedNames<'arena>,
    bound: &'r [(Vec<u8>, Location)],
}

impl Reader<'_, '_> {
    fn location(&self, expression: &Expression<'_>) -> Location {
        let expression = expression.unparenthesized();
        return match expression {
            Expression::Literal(Literal::String(_)) => {
                string_literal(expression).map_or(Location::Unknown, Location::Text)
            }
            Expression::MagicConstant(MagicConstant::Directory(_)) => Location::Directory,
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
            {
                Location::Joined(vec![self.location(binary.lhs), self.location(binary.rhs)])
            }
            Expression::Array(array) => self.each(array.elements.as_slice()),
            Expression::LegacyArray(array) => self.each(array.elements.as_slice()),
            Expression::Variable(Variable::Direct(variable)) => self
                .bound
                .iter()
                .rev()
                .find(|(name, _)| return name.as_slice() == variable.name)
                .map_or(Location::Unknown, |(_, bound)| return bound.clone()),
            Expression::ConstantAccess(access) if access.name.value() == DIRECTORY_SEPARATOR => {
                Location::Text(SEPARATOR.to_string())
            }
            Expression::Call(Call::Function(call)) => self.function(call),
            Expression::Call(Call::Method(call)) => self.rooted(&call.method, &call.argument_list),
            Expression::Call(Call::NullSafeMethod(call)) => {
                self.rooted(&call.method, &call.argument_list)
            }
            Expression::Call(Call::StaticMethod(call)) => self.static_call(call),
            Expression::Access(Access::ClassConstant(access)) => self.constant(access),
            _ => Location::Unknown,
        };
    }

    fn each(&self, elements: &[ArrayElement<'_>]) -> Location {
        return Location::Each(
            elements
                .iter()
                .map(|element| {
                    return match element {
                        ArrayElement::Value(element) => self.location(element.value),
                        ArrayElement::KeyValue(element) => self.location(element.value),
                        ArrayElement::Variadic(_) | ArrayElement::Missing(_) => Location::Unknown,
                    };
                })
                .collect(),
        );
    }

    fn arguments(&self, list: &ArgumentList<'_>) -> Vec<Location> {
        return list
            .arguments
            .iter()
            .map(|argument| {
                return match argument {
                    Argument::Positional(positional) if positional.ellipsis.is_some() => {
                        Location::Unknown
                    }
                    Argument::Positional(_) | Argument::Named(_) => {
                        self.location(argument_value(argument))
                    }
                };
            })
            .collect();
    }

    fn under(&self, root: Root, relative: Option<&Expression<'_>>) -> Location {
        let mut parts = vec![Location::Under(root)];
        parts.extend(relative.map(|relative| return self.location(relative)));
        return Location::Paths(parts);
    }

    fn function(&self, call: &FunctionCall<'_>) -> Location {
        let Expression::Identifier(identifier) = call.function else {
            return Location::Unknown;
        };
        let name = local_name(identifier.value());
        let list = &call.argument_list;
        if let Some(root) = Root::of_helper(&name) {
            return self.under(root, argument(list, 0, "path"));
        }
        return match name.as_str() {
            "dirname" => {
                let levels = match argument(list, 1, "levels").map(Expression::unparenthesized) {
                    None => Some(1),
                    Some(Expression::Literal(Literal::Integer(integer))) => integer
                        .value
                        .and_then(|value| return u32::try_from(value).ok()),
                    Some(_) => None,
                };
                match (argument(list, 0, "path"), levels) {
                    (Some(path), Some(levels)) => Location::Parent {
                        of: Box::new(self.location(path)),
                        levels,
                    },
                    _ => Location::Unknown,
                }
            }
            "realpath" => argument(list, 0, "path")
                .map_or(Location::Unknown, |path| return self.location(path)),
            "join_paths" => Location::Paths(self.arguments(list)),
            "sprintf" => Location::Formatted(self.arguments(list)),
            "glob" if list.arguments.len() == 1 => {
                argument(list, 0, "pattern").map_or(Location::Unknown, |pattern| {
                    return Location::Glob(Box::new(self.location(pattern)));
                })
            }
            _ => Location::Unknown,
        };
    }

    fn rooted(&self, method: &ClassLikeMemberSelector<'_>, list: &ArgumentList<'_>) -> Location {
        let ClassLikeMemberSelector::Identifier(method) = method else {
            return Location::Unknown;
        };
        return Root::of_method(&lower(method.value)).map_or(Location::Unknown, |root| {
            return self.under(root, argument(list, 0, "path"));
        });
    }

    fn class(&self, expression: &Expression<'_>) -> Option<Owner> {
        return match expression {
            Expression::Identifier(identifier) => {
                Some(Owner::Named(text(self.names.get(identifier))))
            }
            Expression::Self_(_) => Some(Owner::Own),
            Expression::Parent(_) => Some(Owner::Parent),
            Expression::Static(_) => Some(Owner::Late),
            _ => None,
        };
    }

    fn static_call(&self, call: &StaticMethodCall<'_>) -> Location {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return Location::Unknown;
        };
        if let Expression::Identifier(identifier) = call.class
            && self.names.get(identifier).eq_ignore_ascii_case(APP_FACADE)
        {
            return self.rooted(&call.method, &call.argument_list);
        }
        let Some(class) = self.class(call.class) else {
            return Location::Unknown;
        };
        if !call.argument_list.arguments.is_empty() {
            return Location::Unknown;
        }
        return Location::Called {
            class,
            method: text(method.value),
        };
    }

    fn constant(&self, access: &ClassConstantAccess<'_>) -> Location {
        let ClassLikeConstantSelector::Identifier(name) = &access.constant else {
            return Location::Unknown;
        };
        let Some(class) = self.class(access.class) else {
            return Location::Unknown;
        };
        if name.value.eq_ignore_ascii_case(CLASS_CONSTANT) {
            return match class {
                Owner::Named(class) => Location::Text(class),
                Owner::Own | Owner::Parent | Owner::Late => Location::Unknown,
            };
        }
        return Location::Constant {
            class,
            name: text(name.value),
        };
    }
}

#[derive(Default)]
struct Collecting {
    classes: Vec<Option<Enclosing>>,
    bound: Vec<(Vec<u8>, Location)>,
    scopes: Vec<(Option<String>, usize)>,
    found: Loads,
}

impl Collecting {
    fn enter(&mut self, method: Option<String>, parameters: &FunctionLikeParameterList<'_>) {
        for (position, parameter) in parameters.parameters.iter().enumerate() {
            let bound = match (&method, parameter.ellipsis) {
                (Some(_), None) => Location::Parameter(position),
                _ => Location::Unknown,
            };
            self.bound.push((parameter.variable.name.to_vec(), bound));
        }
        self.scopes.push((method, parameters.parameters.len()));
    }

    fn leave(&mut self) {
        if let Some((_, parameters)) = self.scopes.pop() {
            self.bound
                .truncate(self.bound.len().saturating_sub(parameters));
        }
    }

    fn method(&self) -> Option<String> {
        return self
            .scopes
            .iter()
            .rev()
            .find_map(|(method, _)| return method.clone());
    }

    fn enclosing(&self) -> Option<Enclosing> {
        return self.classes.last().cloned().flatten();
    }
}

struct Collector<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
    lines: &'c Lines,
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
        expression: &Expression<'_>,
        offset: u32,
    ) {
        if is_callable(expression) {
            return;
        }
        let location = self.reader(collecting).location(expression);
        let method = location
            .takes_arguments()
            .then(|| return collecting.method())
            .flatten();
        collecting.found.inclusions.push(Inclusion {
            line: self.lines.line(offset),
            loading,
            enclosing: collecting.enclosing(),
            method,
            location,
        });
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
        self.record(collecting, loading, argument_value(loaded), offset);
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
        let wanted: &[(usize, &str)] = match lower(method.value).as_str() {
            "group" => return self.group(collecting, list, self.routed(object), offset),
            "loadroutesfrom" => &[(0, "path")],
            "withbroadcasting" => &[(0, "channels")],
            "withcommands" => &[(0, "commands")],
            "addcommandroutepaths" => &[(0, "paths")],
            "withrouting" => &[(1, "web"), (2, "api"), (3, "commands"), (4, "channels")],
            _ => return,
        };
        for (position, name) in wanted {
            if let Some(value) = argument(list, *position, name) {
                self.record(collecting, Loading::Certain, value, offset);
            }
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
        }));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_interface(&self, declared: &'ast Interface<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(Some(Enclosing {
            name: text(self.names.get(&declared.name)),
            parent: None,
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

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.enter(Some(text(method.name.value)), &method.parameter_list);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.enter(None, &function.parameter_list);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.enter(None, &closure.parameter_list);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.enter(None, &arrow.parameter_list);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.leave();
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, collecting: &mut Collecting) {
        let value = match &foreach.target {
            ForeachTarget::Value(target) => target.value,
            ForeachTarget::KeyValue(target) => target.value,
        };
        let name = match value {
            Expression::Variable(Variable::Direct(variable)) => variable.name.to_vec(),
            _ => Vec::new(),
        };
        let location = self.reader(collecting).location(foreach.expression);
        collecting.bound.push((name, location));
    }

    fn walk_out_foreach(&self, _: &'ast Foreach<'arena>, collecting: &mut Collecting) {
        collecting.bound.pop();
    }

    fn walk_in_include_construct(
        &self,
        construct: &'ast IncludeConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.record(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_include_once_construct(
        &self,
        construct: &'ast IncludeOnceConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.record(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_require_construct(
        &self,
        construct: &'ast RequireConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.record(collecting, Loading::Certain, construct.value, offset);
    }

    fn walk_in_require_once_construct(
        &self,
        construct: &'ast RequireOnceConstruct<'arena>,
        collecting: &mut Collecting,
    ) {
        let offset = construct.span().start.offset;
        self.record(collecting, Loading::Certain, construct.value, offset);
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
        if method.value.eq_ignore_ascii_case(b"group") {
            let routed = self.is_route_facade(call.class);
            self.group(collecting, &call.argument_list, routed, offset);
        }
        let reader = self.reader(collecting);
        let (Some(class), arguments) = (
            reader.class(call.class),
            reader.arguments(&call.argument_list),
        ) else {
            return;
        };
        if arguments.iter().any(Location::names_a_path) {
            collecting.found.calls.push(CallSite {
                line: self.lines.line(offset),
                enclosing: collecting.enclosing(),
                class,
                method: text(method.value),
                arguments,
            });
        }
    }
}

pub(crate) fn may_include(contents: &[u8]) -> bool {
    static TRIGGERS: OnceLock<Option<AhoCorasick>> = OnceLock::new();
    return TRIGGERS
        .get_or_init(|| {
            return AhoCorasick::builder()
                .ascii_case_insensitive(true)
                .build(TRIGGERS_WORDS)
                .ok();
        })
        .as_ref()
        .is_none_or(|triggers| return triggers.is_match(contents));
}

pub(crate) fn loads(file: &File, program: &Program<'_>, names: &ResolvedNames<'_>) -> Loads {
    let lines = Lines::of(file.contents.as_ref());
    let mut collecting = Collecting::default();
    Collector {
        names,
        lines: &lines,
    }
    .walk_program(program, &mut collecting);
    return collecting.found;
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Application {
    base: PathBuf,
    app: PathBuf,
    config: PathBuf,
    bootstrap: PathBuf,
    providers: Option<PathBuf>,
    unresolved: Vec<u32>,
}

impl Application {
    fn conventional(root: &Path) -> Self {
        return Self {
            base: root.to_path_buf(),
            app: root.join(Root::App.default_directory()),
            config: root.join(Root::Config.default_directory()),
            bootstrap: root.join(BOOTSTRAP_DIRECTORY),
            providers: None,
            unresolved: Vec::new(),
        };
    }

    fn directory(&self, root: Root) -> PathBuf {
        return match root {
            Root::Base => self.base.clone(),
            Root::App => self.app.clone(),
            Root::Config => self.config.clone(),
            Root::Bootstrap => self.bootstrap.clone(),
            Root::Database | Root::Resources | Root::Public | Root::Storage | Root::Lang => {
                self.base.join(root.default_directory())
            }
        };
    }

    pub(crate) fn config(&self) -> &Path {
        return &self.config;
    }

    pub(crate) fn providers(&self) -> Option<&Path> {
        return self.providers.as_deref();
    }

    pub(crate) fn unresolved(&self) -> &[u32] {
        return &self.unresolved;
    }
}

#[derive(Default)]
struct Wiring {
    configure: Option<(u32, Option<Location>)>,
    config: Option<(u32, Location)>,
    app: Option<(u32, Location)>,
    providers: Vec<(u32, bool)>,
}

struct WiringReader<'w, 'arena> {
    names: &'w ResolvedNames<'arena>,
    lines: &'w Lines,
}

impl WiringReader<'_, '_> {
    const fn reader(&self) -> Reader<'_, '_> {
        return Reader {
            names: self.names,
            bound: &[],
        };
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Wiring> for WiringReader<'_, 'arena> {
    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        wiring: &mut Wiring,
    ) {
        let (ClassLikeMemberSelector::Identifier(method), Expression::Identifier(class)) =
            (&call.method, call.class)
        else {
            return;
        };
        if !method.value.eq_ignore_ascii_case(b"configure")
            || !self.names.get(class).eq_ignore_ascii_case(APPLICATION)
        {
            return;
        }
        let base = argument(&call.argument_list, 0, "basePath")
            .filter(|base| {
                return !matches!(
                    base.unparenthesized(),
                    Expression::Literal(Literal::Null(_))
                );
            })
            .map(|base| return self.reader().location(base));
        wiring.configure = Some((call.span().end.offset, base));
        wiring.providers.push((call.span().end.offset, true));
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, wiring: &mut Wiring) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let list = &call.argument_list;
        let line = self.lines.line(call.span().start.offset);
        match lower(method.value).as_str() {
            "useconfigpath" => {
                wiring.config = argument(list, 0, "path")
                    .map(|path| return (line, self.reader().location(path)));
            }
            "useapppath" => {
                wiring.app = argument(list, 0, "path")
                    .map(|path| return (line, self.reader().location(path)));
            }
            "withproviders" => {
                let enabled = !matches!(
                    argument(list, 1, "withBootstrapProviders").map(Expression::unparenthesized),
                    Some(Expression::Literal(Literal::False(_)))
                );
                wiring.providers.push((call.span().end.offset, enabled));
            }
            _ => {}
        }
    }
}

struct Frame {
    directory: PathBuf,
    own: Option<Enclosing>,
    late: Option<String>,
    arguments: Vec<Option<Vec<String>>>,
    depth: usize,
}

impl Frame {
    fn of(includer: &Path, enclosing: Option<&Enclosing>) -> Option<Self> {
        return Some(Self {
            directory: includer.parent()?.to_path_buf(),
            own: enclosing.cloned(),
            late: enclosing.map(|enclosing| return enclosing.name.clone()),
            arguments: Vec::new(),
            depth: 0,
        });
    }
}

enum Member<'m> {
    Constant(&'m str),
    Method(&'m str),
}

enum Found {
    Here {
        location: Location,
        enclosing: Enclosing,
    },
    Inherited(String),
    Opaque,
}

enum Declared {
    Evaluable(Location),
    Opaque,
}

struct Finder<'f, 'arena> {
    names: &'f ResolvedNames<'arena>,
    class: &'f str,
    member: &'f Member<'f>,
}

impl Finder<'_, '_> {
    const fn reader(&self) -> Reader<'_, '_> {
        return Reader {
            names: self.names,
            bound: &[],
        };
    }

    fn here(&self, class: &Class<'_>) -> Option<Declared> {
        for member in &class.members {
            match (member, self.member) {
                (ClassLikeMember::Constant(constant), Member::Constant(name)) => {
                    if let Some(item) = constant
                        .items
                        .iter()
                        .find(|item| return item.name.value == name.as_bytes())
                    {
                        return Some(Declared::Evaluable(self.reader().location(item.value)));
                    }
                }
                (ClassLikeMember::Method(method), Member::Method(name))
                    if method.name.value.eq_ignore_ascii_case(name.as_bytes()) =>
                {
                    let MethodBody::Concrete(block) = &method.body else {
                        return Some(Declared::Opaque);
                    };
                    return Some(match block.statements.as_slice() {
                        [Statement::Return(returned)] => {
                            returned.value.map_or(Declared::Opaque, |value| {
                                return Declared::Evaluable(self.reader().location(value));
                            })
                        }
                        _ => Declared::Opaque,
                    });
                }
                _ => {}
            }
        }
        return None;
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Option<Found>> for Finder<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, found: &mut Option<Found>) {
        let name = text(self.names.get(&class.name));
        if found.is_some() || !name.eq_ignore_ascii_case(self.class) {
            return;
        }
        let parent = class
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map(|parent| return text(self.names.get(parent)));
        *found = Some(match self.here(class) {
            Some(Declared::Evaluable(location)) => Found::Here {
                location,
                enclosing: Enclosing { name, parent },
            },
            Some(Declared::Opaque) => Found::Opaque,
            None => parent.map_or(Found::Opaque, Found::Inherited),
        });
    }
}

struct Resolver<'r> {
    project: &'r Project,
    application: &'r Application,
}

fn display(path: &Path) -> String {
    return path.to_string_lossy().into_owned();
}

fn normalized(path: &Path) -> PathBuf {
    let mut parts: Vec<Component<'_>> = Vec::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::ParentDir => {
                if matches!(parts.last(), Some(Component::Normal(_))) {
                    parts.pop();
                } else if !matches!(
                    parts.last(),
                    Some(Component::RootDir | Component::Prefix(_))
                ) {
                    parts.push(component);
                }
            }
            Component::Normal(_) | Component::RootDir | Component::Prefix(_) => {
                parts.push(component);
            }
        }
    }
    return parts.iter().collect();
}

fn dirname(path: &str, levels: u32) -> String {
    let mut current = normalized(Path::new(path));
    for _ in 0..levels {
        current = current
            .parent()
            .map_or_else(|| return current.clone(), Path::to_path_buf);
    }
    return display(&current);
}

fn joined_path(base: &str, relative: &str) -> String {
    if relative.is_empty() {
        return base.to_owned();
    }
    return format!(
        "{base}{SEPARATOR}{}",
        relative.trim_start_matches(SEPARATOR)
    );
}

fn formatted(format: &str, arguments: &[String]) -> Option<String> {
    let mut output = String::with_capacity(format.len());
    let mut remaining = arguments.iter();
    let mut characters = format.chars();
    while let Some(character) = characters.next() {
        if character != '%' {
            output.push(character);
            continue;
        }
        match characters.next()? {
            '%' => output.push('%'),
            's' => output.push_str(remaining.next()?),
            _ => return None,
        }
    }
    return Some(output);
}

fn wildcard(pattern: &[u8], name: &[u8]) -> bool {
    if name.first() == Some(&b'.') && pattern.first() != Some(&b'.') {
        return false;
    }
    let (mut at_pattern, mut at_name) = (0_usize, 0_usize);
    let mut star: Option<(usize, usize)> = None;
    while at_name < name.len() {
        match (pattern.get(at_pattern), name.get(at_name)) {
            (Some(b'*'), _) => {
                star = Some((at_pattern, at_name));
                at_pattern = at_pattern.saturating_add(1);
            }
            (Some(b'?'), Some(_)) => {
                at_pattern = at_pattern.saturating_add(1);
                at_name = at_name.saturating_add(1);
            }
            (Some(expected), Some(actual)) if expected == actual => {
                at_pattern = at_pattern.saturating_add(1);
                at_name = at_name.saturating_add(1);
            }
            _ => {
                let Some((star_pattern, star_name)) = star else {
                    return false;
                };
                at_pattern = star_pattern.saturating_add(1);
                at_name = star_name.saturating_add(1);
                star = Some((star_pattern, at_name));
            }
        }
    }
    return pattern
        .get(at_pattern..)
        .is_some_and(|rest| return rest.iter().all(|byte| return *byte == b'*'));
}

impl Resolver<'_> {
    fn values(&self, location: &Location, frame: &Frame) -> Option<Vec<String>> {
        let values = match location {
            Location::Text(value) => vec![value.clone()],
            Location::Directory => vec![display(&frame.directory)],
            Location::Under(root) => vec![display(&self.application.directory(*root))],
            Location::Joined(parts) => self.combined(parts, frame, |left, right| {
                return Some(format!("{left}{right}"));
            })?,
            Location::Paths(parts) => self.combined(parts, frame, |left, right| {
                return Some(joined_path(left, right));
            })?,
            Location::Parent { of, levels } => self
                .values(of, frame)?
                .iter()
                .map(|path| return dirname(path, *levels))
                .collect(),
            Location::Formatted(parts) => {
                let (format, arguments) = parts.split_first()?;
                let mut combinations: Vec<Vec<String>> = vec![Vec::new()];
                for argument in arguments {
                    let values = self.values(argument, frame)?;
                    combinations = combinations
                        .iter()
                        .flat_map(|combination| {
                            return values.iter().map(move |value| {
                                let mut extended = combination.clone();
                                extended.push(value.clone());
                                return extended;
                            });
                        })
                        .collect();
                }
                let formats = self.values(format, frame)?;
                formats
                    .iter()
                    .flat_map(|format| {
                        return combinations
                            .iter()
                            .map(move |combination| return formatted(format, combination));
                    })
                    .collect::<Option<Vec<String>>>()?
            }
            Location::Glob(pattern) => self
                .values(pattern, frame)?
                .iter()
                .flat_map(|pattern| return self.glob(pattern))
                .map(|path| return display(&path))
                .collect(),
            Location::Each(items) => {
                let mut values = Vec::new();
                for item in items {
                    values.extend(self.values(item, frame)?);
                }
                values
            }
            Location::Constant { class, name } => {
                self.member(class, &Member::Constant(name), frame)?
            }
            Location::Called { class, method } => {
                self.member(class, &Member::Method(method), frame)?
            }
            Location::Parameter(position) => frame.arguments.get(*position)?.clone()?,
            Location::Unknown => return None,
        };
        return (values.len() <= VALUES).then_some(values);
    }

    fn combined(
        &self,
        parts: &[Location],
        frame: &Frame,
        join: impl Fn(&str, &str) -> Option<String>,
    ) -> Option<Vec<String>> {
        let (first, rest) = parts.split_first()?;
        let mut values = self.values(first, frame)?;
        for part in rest {
            let right = self.values(part, frame)?;
            values = values
                .iter()
                .flat_map(|left| return right.iter().map(|right| return join(left, right)))
                .collect::<Option<Vec<String>>>()?;
            if values.len() > VALUES {
                return None;
            }
        }
        return Some(values);
    }

    fn member(&self, class: &Owner, member: &Member<'_>, frame: &Frame) -> Option<Vec<String>> {
        if frame.depth >= DEPTH {
            return None;
        }
        let (mut current, late) = match class {
            Owner::Named(name) => (name.clone(), Some(name.clone())),
            Owner::Own => (frame.own.as_ref()?.name.clone(), frame.late.clone()),
            Owner::Parent => (frame.own.as_ref()?.parent.clone()?, frame.late.clone()),
            Owner::Late => (frame.late.clone()?, frame.late.clone()),
        };
        for _ in 0..DEPTH {
            let (path, found) = self.declared(&current, member)?;
            match found {
                Found::Here {
                    location,
                    enclosing,
                } => {
                    let inner = Frame {
                        directory: path.parent()?.to_path_buf(),
                        own: Some(enclosing),
                        late,
                        arguments: Vec::new(),
                        depth: frame.depth.saturating_add(1),
                    };
                    return self.values(&location, &inner);
                }
                Found::Inherited(parent) => current = parent,
                Found::Opaque => return None,
            }
        }
        return None;
    }

    fn declared(&self, class: &str, member: &Member<'_>) -> Option<(PathBuf, Found)> {
        let path = self.project.class_file(class)?;
        let contents = self.project.read(&path).ok()?;
        let file = File::ephemeral(
            std::borrow::Cow::Owned(display(&path).into_bytes()),
            std::borrow::Cow::Owned(contents),
        );
        let arena = LocalArena::new();
        let program = parse_file(&arena, &file);
        let names = NameResolver::new(&arena).resolve(program);
        let mut found = None;
        Finder {
            names: &names,
            class: class.trim_start_matches('\\'),
            member,
        }
        .walk_program(program, &mut found);
        return found.map(|found| return (path, found));
    }

    fn glob(&self, pattern: &str) -> Vec<PathBuf> {
        let mut current: Vec<PathBuf> = vec![PathBuf::new()];
        for component in normalized(Path::new(pattern)).components() {
            let Component::Normal(segment) = component else {
                current = current
                    .into_iter()
                    .map(|path| return path.join(component))
                    .collect();
                continue;
            };
            let segment = segment.as_encoded_bytes();
            if !segment
                .iter()
                .any(|byte| return matches!(byte, b'*' | b'?'))
            {
                current = current
                    .into_iter()
                    .map(|path| return path.join(component))
                    .collect();
                continue;
            }
            current = current
                .iter()
                .flat_map(|directory| return self.project.children(directory))
                .filter(|child| {
                    return child.file_name().is_some_and(|name| {
                        return wildcard(segment, name.as_encoded_bytes());
                    });
                })
                .collect();
        }
        current.retain(|path| return self.project.exists(path));
        current.sort();
        current.dedup();
        return current;
    }

    fn single(&self, location: &Location, directory: &Path) -> Option<PathBuf> {
        let frame = Frame {
            directory: directory.to_path_buf(),
            own: None,
            late: None,
            arguments: Vec::new(),
            depth: 0,
        };
        let values = self.values(location, &frame)?;
        let [value] = values.as_slice() else {
            return None;
        };
        return Some(normalized(Path::new(value)));
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Resolved {
    Files(Vec<PathBuf>),
    Unknown,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Called {
    pub(crate) matched: bool,
    pub(crate) files: Vec<PathBuf>,
    pub(crate) unresolved: Vec<(PathBuf, u32)>,
}

impl Project {
    pub(crate) fn application(&self) -> io::Result<Option<Application>> {
        let path = self.root.join(BOOTSTRAP);
        let contents = match self.read(&path) {
            Ok(contents) => contents,
            Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
            Err(error) => return Err(error),
        };
        let file = File::ephemeral(
            std::borrow::Cow::Borrowed(BOOTSTRAP.as_bytes()),
            std::borrow::Cow::Owned(contents),
        );
        let arena = LocalArena::new();
        let program = parse_file(&arena, &file);
        let names = NameResolver::new(&arena).resolve(program);
        let lines = Lines::of(file.contents.as_ref());
        let mut wiring = Wiring::default();
        WiringReader {
            names: &names,
            lines: &lines,
        }
        .walk_program(program, &mut wiring);
        let mut application = Application::conventional(&self.root);
        let directory = self.root.join(BOOTSTRAP_DIRECTORY);
        if let Some((end, Some(base))) = &wiring.configure {
            let resolved = Resolver {
                project: self,
                application: &application,
            }
            .single(base, &directory);
            match resolved {
                Some(base) => application = Application::conventional(&base),
                None => application.unresolved.push(lines.line(*end)),
            }
        }
        let laravel = application.base.join(LARAVEL_DIRECTORY);
        if self.directory_exists(&laravel) {
            application.bootstrap = laravel;
        }
        let wired = [(Root::Config, &wiring.config), (Root::App, &wiring.app)];
        for (root, (line, location)) in wired
            .into_iter()
            .filter_map(|(root, wired)| return wired.as_ref().map(|wired| return (root, wired)))
        {
            let resolved = Resolver {
                project: self,
                application: &application,
            }
            .single(location, &directory);
            match (resolved, root) {
                (Some(path), Root::Config) => application.config = path,
                (Some(path), _) => application.app = path,
                (None, _) => application.unresolved.push(*line),
            }
        }
        let enabled = wiring
            .providers
            .iter()
            .max_by_key(|(end, _)| return *end)
            .is_some_and(|(_, enabled)| return *enabled);
        if wiring.configure.is_some() && enabled {
            application.providers = Some(application.bootstrap.join(PROVIDERS));
        }
        return Ok(Some(application));
    }

    pub(crate) fn scripts(&self, application: &Application) -> Vec<PathBuf> {
        let mut scripts = vec![self.root.join(BOOTSTRAP)];
        scripts.extend(
            application
                .providers
                .iter()
                .filter(|providers| return self.exists(providers))
                .cloned(),
        );
        scripts.extend(self.files_under(std::slice::from_ref(&application.config)));
        scripts.retain(|script| return self.holds_script(script));
        scripts.sort();
        scripts.dedup();
        return scripts;
    }

    pub(crate) fn holds_script(&self, path: &Path) -> bool {
        return path.starts_with(&self.root) && !self.is_vendored(path);
    }

    pub(crate) fn resolve(
        &self,
        application: &Application,
        includer: &Path,
        inclusion: &Inclusion,
    ) -> Resolved {
        let Some(frame) = Frame::of(includer, inclusion.enclosing.as_ref()) else {
            return Resolved::Unknown;
        };
        return self.resolve_in(application, inclusion, &frame);
    }

    pub(crate) fn resolve_called(
        &self,
        application: &Application,
        includer: &Path,
        inclusion: &Inclusion,
        calls: &[(PathBuf, CallSite)],
    ) -> Called {
        let mut called = Called::default();
        let resolver = Resolver {
            project: self,
            application,
        };
        for (caller, site) in calls
            .iter()
            .filter(|(_, site)| return site.calls(inclusion))
        {
            called.matched = true;
            let frame = Frame::of(caller, site.enclosing.as_ref()).and_then(|outer| {
                let arguments = site
                    .arguments
                    .iter()
                    .map(|argument| return resolver.values(argument, &outer))
                    .collect();
                let mut frame = Frame::of(includer, inclusion.enclosing.as_ref())?;
                frame.arguments = arguments;
                return Some(frame);
            });
            match frame.map(|frame| return self.resolve_in(application, inclusion, &frame)) {
                Some(Resolved::Files(files)) => called.files.extend(files),
                Some(Resolved::Unknown) | None => {
                    called.unresolved.push((caller.clone(), site.line));
                }
            }
        }
        called.files.sort();
        called.files.dedup();
        return called;
    }

    fn resolve_in(
        &self,
        application: &Application,
        inclusion: &Inclusion,
        frame: &Frame,
    ) -> Resolved {
        let resolver = Resolver {
            project: self,
            application,
        };
        let Some(values) = resolver.values(&inclusion.location, frame) else {
            return Resolved::Unknown;
        };
        let files: BTreeSet<PathBuf> = values
            .iter()
            .map(|value| return normalized(Path::new(value)))
            .filter(|path| return path.is_absolute() && self.exists(path))
            .collect();
        return Resolved::Files(files.into_iter().collect());
    }

    pub(crate) fn children(&self, directory: &Path) -> Vec<PathBuf> {
        let mut children: BTreeSet<PathBuf> = std::fs::read_dir(directory)
            .into_iter()
            .flatten()
            .filter_map(|entry| return entry.ok().map(|entry| return entry.path()))
            .collect();
        for (path, overlaid) in &self.overlay {
            let Ok(rest) = path.strip_prefix(directory) else {
                continue;
            };
            if let (Overlaid::Contents(_), Some(first)) = (overlaid, rest.components().next()) {
                children.insert(directory.join(first));
            }
        }
        return children.into_iter().collect();
    }

    fn directory_exists(&self, directory: &Path) -> bool {
        return directory.is_dir()
            || self.overlay.iter().any(|(path, overlaid)| {
                return matches!(overlaid, Overlaid::Contents(_)) && path.starts_with(directory);
            });
    }
}
