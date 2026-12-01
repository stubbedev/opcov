use std::path::Path;

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    Access, Argument, ArgumentList, ArrayElement, BinaryOperator, Call, ClassConstantAccess,
    ClassLikeConstantSelector, ClassLikeMemberSelector, CompositeString, Expression, FunctionCall,
    Literal, MagicConstant, MethodCall, Program, Statement, StaticMethodCall, StringPart,
    UnaryPrefixOperator, Variable,
};
use serde::{Deserialize, Serialize};

use crate::laravel::APP_FACADE;
use crate::syntax::{argument_value, class_or_string, string_literal};

pub(super) const SEPARATOR: char = '/';
pub(super) const BOOTSTRAP_DIRECTORY: &str = "bootstrap";
pub(super) const FILE_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\File";
const FINDER: &[u8] = b"Symfony\\Component\\Finder\\Finder";
const CLASS_CONSTANT: &[u8] = b"class";
const DIRECTORY_SEPARATOR: &[u8] = b"DIRECTORY_SEPARATOR";
const ENVIRONMENTS: [&[u8]; 2] = [b"$_ENV", b"$_SERVER"];
const FILESYSTEMS: [&[u8]; 2] = [b"files", b"filesystem"];
const MIGRATOR_BINDING: &[u8] = b"migrator";
const MIGRATOR: &str = "Illuminate\\Database\\Migrations\\Migrator";
const SHALLOW_DEPTHS: [&str; 2] = ["0", "== 0"];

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

    pub(super) const fn default_directory(self) -> &'static str {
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

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Depth {
    Shallow,
    Recursive,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Entries {
    Names,
    Paths,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Listing {
    pub(super) directory: Location,
    pub(super) depth: Depth,
    pub(super) entries: Entries,
    pub(super) pattern: Option<String>,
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
    Listing(Box<Listing>),
    Migrations(Box<Self>),
    Each(Vec<Self>),
    Constant { class: Owner, name: String },
    Called { class: Owner, method: String },
    Parameter { position: usize, name: String },
    Environment(String),
    Coalesce(Box<Self>, Box<Self>),
    Unknown,
}

impl Location {
    pub(super) fn parts(&self) -> Vec<&Self> {
        return match self {
            Self::Joined(parts)
            | Self::Paths(parts)
            | Self::Formatted(parts)
            | Self::Each(parts) => parts.iter().collect(),
            Self::Parent { of, .. } | Self::Glob(of) | Self::Migrations(of) => vec![of.as_ref()],
            Self::Listing(listing) => vec![&listing.directory],
            Self::Coalesce(first, second) => vec![first.as_ref(), second.as_ref()],
            Self::Text(_)
            | Self::Directory
            | Self::Under(_)
            | Self::Constant { .. }
            | Self::Called { .. }
            | Self::Parameter { .. }
            | Self::Environment(_)
            | Self::Unknown => Vec::new(),
        };
    }

    pub(super) fn takes_arguments(&self) -> bool {
        return matches!(self, Self::Parameter { .. })
            || self.parts().into_iter().any(Self::takes_arguments);
    }

    pub(super) fn names_class(&self, class: &str) -> bool {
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
                .into_iter()
                .any(|part| return part.names_class(class)),
        };
    }

    pub(super) fn lists(&self) -> bool {
        return matches!(self, Self::Glob(_) | Self::Listing(_) | Self::Migrations(_))
            || self.parts().into_iter().any(Self::lists);
    }
}

pub(super) fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

pub(super) fn lower(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).to_ascii_lowercase();
}

fn local_name(written: &[u8]) -> String {
    let name = written
        .rsplit(|byte| return *byte == b'\\')
        .next()
        .unwrap_or(written);
    return lower(name);
}

pub(super) fn argument<'a, 'arena>(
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

pub(super) const fn is_callable(expression: &Expression<'_>) -> bool {
    return matches!(
        expression.unparenthesized(),
        Expression::Closure(_) | Expression::ArrowFunction(_) | Expression::PartialApplication(_)
    );
}

pub(super) fn is_filesystem(names: &ResolvedNames<'_>, object: &Expression<'_>) -> bool {
    return match object.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => {
            let name = variable.name.strip_prefix(b"$").unwrap_or(variable.name);
            FILESYSTEMS
                .iter()
                .any(|filesystem| return name.eq_ignore_ascii_case(filesystem))
        }
        Expression::Access(Access::Property(access)) => match &access.property {
            ClassLikeMemberSelector::Identifier(property) => FILESYSTEMS
                .iter()
                .any(|filesystem| return property.value.eq_ignore_ascii_case(filesystem)),
            ClassLikeMemberSelector::Variable(_)
            | ClassLikeMemberSelector::Expression(_)
            | ClassLikeMemberSelector::Missing(_) => false,
        },
        Expression::Identifier(identifier) => {
            names.get(identifier).eq_ignore_ascii_case(FILE_FACADE)
        }
        _ => false,
    };
}

fn environment(array: &Expression<'_>, index: &Expression<'_>) -> Location {
    let Expression::Variable(Variable::Direct(variable)) = array else {
        return Location::Unknown;
    };
    if !ENVIRONMENTS.contains(&variable.name) {
        return Location::Unknown;
    }
    return string_literal(index).map_or(Location::Unknown, Location::Environment);
}

pub(super) fn is_migrator(names: &ResolvedNames<'_>, object: &Expression<'_>) -> bool {
    let binds = |text: &[u8]| return text.eq_ignore_ascii_case(MIGRATOR_BINDING);
    return match object.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => {
            binds(variable.name.strip_prefix(b"$").unwrap_or(variable.name))
        }
        Expression::Access(Access::Property(access)) => matches!(
            &access.property,
            ClassLikeMemberSelector::Identifier(property) if binds(property.value)
        ),
        Expression::ArrayAccess(access) => {
            string_literal(access.index).is_some_and(|index| return binds(index.as_bytes()))
        }
        Expression::Call(Call::Function(call)) => {
            let Expression::Identifier(function) = call.function else {
                return false;
            };
            let resolves = [b"app".as_slice(), b"resolve"]
                .iter()
                .any(|name| return function.value().eq_ignore_ascii_case(name));
            resolves
                && argument(&call.argument_list, 0, "abstract").is_some_and(|abstract_| {
                    return string_literal(abstract_)
                        .is_some_and(|binding| return binds(binding.as_bytes()))
                        || class_or_string(names, abstract_)
                            .is_some_and(|class| return class.eq_ignore_ascii_case(MIGRATOR));
                })
        }
        _ => false,
    };
}

pub(super) struct Reader<'r, 'arena> {
    pub(super) names: &'r ResolvedNames<'arena>,
    pub(super) bound: &'r [(Vec<u8>, Location)],
}

impl Reader<'_, '_> {
    pub(super) fn location(&self, expression: &Expression<'_>) -> Location {
        let expression = expression.unparenthesized();
        return match expression {
            Expression::Literal(Literal::String(_)) => {
                string_literal(expression).map_or(Location::Unknown, Location::Text)
            }
            Expression::CompositeString(CompositeString::Interpolated(string)) => Location::Joined(
                string
                    .parts
                    .iter()
                    .map(|part| {
                        return match part {
                            StringPart::Literal(literal) => {
                                literal.value.map_or(Location::Unknown, |value| {
                                    return Location::Text(text(value));
                                })
                            }
                            StringPart::Expression(inner) => self.location(inner),
                            StringPart::BracedExpression(braced) => {
                                self.location(braced.expression)
                            }
                        };
                    })
                    .collect(),
            ),
            Expression::MagicConstant(MagicConstant::Directory(_)) => Location::Directory,
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
            {
                Location::Joined(vec![self.location(binary.lhs), self.location(binary.rhs)])
            }
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::NullCoalesce(_)) =>
            {
                Location::Coalesce(
                    Box::new(self.location(binary.lhs)),
                    Box::new(self.location(binary.rhs)),
                )
            }
            Expression::UnaryPrefix(unary)
                if matches!(unary.operator, UnaryPrefixOperator::StringCast(_, _)) =>
            {
                self.location(unary.operand)
            }
            Expression::Array(array) => self.each(array.elements.as_slice()),
            Expression::LegacyArray(array) => self.each(array.elements.as_slice()),
            Expression::Variable(Variable::Direct(variable)) => self.variable(variable.name),
            Expression::ArrayAccess(access) => environment(access.array, access.index),
            Expression::ConstantAccess(access) if access.name.value() == DIRECTORY_SEPARATOR => {
                Location::Text(SEPARATOR.to_string())
            }
            Expression::Call(Call::Function(call)) => self.function(call),
            Expression::Call(Call::Method(call)) => self.method(call),
            Expression::Call(Call::NullSafeMethod(call)) => {
                self.rooted(&call.method, &call.argument_list)
            }
            Expression::Call(Call::StaticMethod(call)) => self.static_call(call),
            Expression::Access(Access::ClassConstant(access)) => self.constant(access),
            _ => Location::Unknown,
        };
    }

    pub(super) fn variable(&self, name: &[u8]) -> Location {
        return self
            .bound
            .iter()
            .rev()
            .find(|(bound, _)| return bound.as_slice() == name)
            .map_or(Location::Unknown, |(_, bound)| return bound.clone());
    }

    fn each(&self, elements: &[ArrayElement<'_>]) -> Location {
        return Location::Each(
            elements
                .iter()
                .map(|element| {
                    return match element {
                        ArrayElement::Value(element) => self.location(element.value),
                        ArrayElement::KeyValue(element) => self.location(element.value),
                        ArrayElement::Variadic(element) => self.location(element.value),
                        ArrayElement::Missing(_) => Location::Unknown,
                    };
                })
                .collect(),
        );
    }

    pub(super) fn arguments(&self, list: &ArgumentList<'_>) -> Vec<Location> {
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

    fn argument_location(&self, list: &ArgumentList<'_>, position: usize, name: &str) -> Location {
        return argument(list, position, name)
            .map_or(Location::Unknown, |value| return self.location(value));
    }

    fn under(&self, root: Root, relative: Option<&Expression<'_>>) -> Location {
        let mut parts = vec![Location::Under(root)];
        parts.extend(relative.map(|relative| return self.location(relative)));
        return Location::Paths(parts);
    }

    fn listing(&self, list: &ArgumentList<'_>, depth: Depth, entries: Entries) -> Location {
        return Location::Listing(Box::new(Listing {
            directory: self.argument_location(list, 0, "directory"),
            depth,
            entries,
            pattern: None,
        }));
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
            "realpath" | "array_values" | "array_unique" | "iterator_to_array" => {
                self.argument_location(list, 0, "path")
            }
            "array_merge" => Location::Each(self.arguments(list)),
            "join_paths" => Location::Paths(self.arguments(list)),
            "sprintf" => Location::Formatted(self.arguments(list)),
            "glob" if list.arguments.len() == 1 => {
                Location::Glob(Box::new(self.argument_location(list, 0, "pattern")))
            }
            "scandir" if list.arguments.len() == 1 => {
                self.listing(list, Depth::Shallow, Entries::Names)
            }
            "getenv" | "env" => argument(list, 0, "key").and_then(string_literal).map_or(
                Location::Unknown,
                |variable| {
                    let named = Location::Environment(variable);
                    return argument(list, 1, "default").map_or_else(
                        || return named.clone(),
                        |fallback| {
                            return Location::Coalesce(
                                Box::new(named.clone()),
                                Box::new(self.location(fallback)),
                            );
                        },
                    );
                },
            ),
            _ => Location::Unknown,
        };
    }

    fn method(&self, call: &MethodCall<'_>) -> Location {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return Location::Unknown;
        };
        let name = lower(method.value);
        let list = &call.argument_list;
        if let Some((listing, true)) = self.finder_step(call) {
            return Location::Listing(Box::new(listing));
        }
        return match name.as_str() {
            "getpathname" | "getrealpath" | "__tostring" => self.location(call.object),
            "files" if is_filesystem(self.names, call.object) => {
                self.listing(list, Depth::Shallow, Entries::Paths)
            }
            "allfiles" if is_filesystem(self.names, call.object) => {
                self.listing(list, Depth::Recursive, Entries::Paths)
            }
            "glob" if is_filesystem(self.names, call.object) => {
                Location::Glob(Box::new(self.argument_location(list, 0, "pattern")))
            }
            _ => self.rooted(&call.method, list),
        };
    }

    fn finder_root(&self, class: &Expression<'_>) -> Option<(Listing, bool)> {
        let Expression::Identifier(class) = class else {
            return None;
        };
        if !self.names.get(class).eq_ignore_ascii_case(FINDER) {
            return None;
        }
        return Some((
            Listing {
                directory: Location::Unknown,
                depth: Depth::Recursive,
                entries: Entries::Paths,
                pattern: None,
            },
            false,
        ));
    }

    fn finder_chain(&self, expression: &Expression<'_>) -> Option<(Listing, bool)> {
        return match expression.unparenthesized() {
            Expression::Call(Call::Method(call)) => self.finder_step(call),
            Expression::Call(Call::StaticMethod(call)) => self.finder_root(call.class),
            Expression::Instantiation(instantiation) => self.finder_root(instantiation.class),
            _ => None,
        };
    }

    fn finder_step(&self, call: &MethodCall<'_>) -> Option<(Listing, bool)> {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return None;
        };
        let (mut listing, mut located) = self.finder_chain(call.object)?;
        let list = &call.argument_list;
        match lower(method.value).as_str() {
            "in" => {
                listing.directory = self.argument_location(list, 0, "dirs");
                located = true;
            }
            "name" => {
                listing.pattern = argument(list, 0, "patterns").and_then(string_literal);
            }
            "depth" => {
                let levels = argument(list, 0, "levels").map(Expression::unparenthesized);
                let shallow = match levels {
                    Some(Expression::Literal(Literal::Integer(integer))) => {
                        integer.value == Some(0)
                    }
                    Some(other) => string_literal(other)
                        .is_some_and(|depth| return SHALLOW_DEPTHS.contains(&depth.as_str())),
                    None => false,
                };
                listing.depth = if shallow {
                    Depth::Shallow
                } else {
                    Depth::Recursive
                };
            }
            _ => {}
        }
        return Some((listing, located));
    }

    pub(super) fn rooted(
        &self,
        method: &ClassLikeMemberSelector<'_>,
        list: &ArgumentList<'_>,
    ) -> Location {
        let ClassLikeMemberSelector::Identifier(method) = method else {
            return Location::Unknown;
        };
        return Root::of_method(&lower(method.value)).map_or(Location::Unknown, |root| {
            return self.under(root, argument(list, 0, "path"));
        });
    }

    pub(super) fn class(&self, expression: &Expression<'_>) -> Option<Owner> {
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
        if let Expression::Identifier(identifier) = call.class {
            let class = self.names.get(identifier);
            if class.eq_ignore_ascii_case(APP_FACADE) {
                return self.rooted(&call.method, &call.argument_list);
            }
            if class.eq_ignore_ascii_case(FILE_FACADE) {
                let list = &call.argument_list;
                return match lower(method.value).as_str() {
                    "files" => self.listing(list, Depth::Shallow, Entries::Paths),
                    "allfiles" => self.listing(list, Depth::Recursive, Entries::Paths),
                    "glob" => Location::Glob(Box::new(self.argument_location(list, 0, "pattern"))),
                    _ => Location::Unknown,
                };
            }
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

pub(super) fn array_elements<'e, 'arena>(
    expression: &'e Expression<'arena>,
) -> Option<&'e [ArrayElement<'arena>]> {
    return match expression.unparenthesized() {
        Expression::Array(array) => Some(array.elements.as_slice()),
        Expression::LegacyArray(array) => Some(array.elements.as_slice()),
        _ => None,
    };
}

pub(super) fn configured<'p, 'arena>(
    program: &'p Program<'arena>,
    key: &str,
) -> Option<&'p Expression<'arena>> {
    let returned = program.statements.iter().find_map(|statement| {
        return match statement {
            Statement::Return(returned) => returned.value,
            _ => None,
        };
    })?;
    return array_elements(returned)?.iter().find_map(|element| {
        return match element {
            ArrayElement::KeyValue(pair) if string_literal(pair.key).as_deref() == Some(key) => {
                Some(pair.value)
            }
            _ => None,
        };
    });
}

pub(super) fn is_php(text: &str) -> bool {
    return Path::new(text)
        .extension()
        .is_some_and(|extension| return extension == "php");
}
