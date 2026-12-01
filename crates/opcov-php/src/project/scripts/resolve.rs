use std::borrow::Cow;
use std::collections::BTreeSet;
use std::path::{Component, Path, PathBuf};

use mago_allocator::LocalArena;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_syntax::cst::{
    Class, ClassLikeMember, ClassLikeMemberSelector, Expression, MethodBody, Program, Statement,
    StaticMethodCall,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;

use super::Application;
use super::collect::Enclosing;
use super::location::{Depth, Entries, Listing, Location, Owner, Reader, SEPARATOR, is_php, text};
use crate::project::Project;

const DEPTH: usize = 8;
const VALUES: usize = 256;
const MIGRATIONS: &str = "*_*.php";

pub(super) type Arguments = Vec<(Option<String>, Option<Vec<String>>)>;

pub(super) struct Frame {
    pub(super) directory: PathBuf,
    pub(super) own: Option<Enclosing>,
    pub(super) late: Option<String>,
    pub(super) arguments: Arguments,
    pub(super) depth: usize,
}

impl Frame {
    pub(super) fn of(file: &Path, own: Option<&Enclosing>, late: Option<&str>) -> Option<Self> {
        return Some(Self {
            directory: file.parent()?.to_path_buf(),
            own: own.cloned(),
            late: late
                .map(str::to_owned)
                .or_else(|| return own.map(|own| return own.name.clone())),
            arguments: Vec::new(),
            depth: 0,
        });
    }

    fn argument(&self, position: usize, name: &str) -> Option<Vec<String>> {
        return self
            .arguments
            .iter()
            .find(|(named, _)| return named.as_deref() == Some(name))
            .or_else(|| {
                return self
                    .arguments
                    .iter()
                    .filter(|(named, _)| return named.is_none())
                    .nth(position);
            })
            .and_then(|(_, values)| return values.clone());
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

pub(super) struct Shape {
    pub(super) path: PathBuf,
    pub(super) name: String,
    pub(super) parent: Option<String>,
    pub(super) methods: BTreeSet<String>,
    pub(super) forwarding: BTreeSet<String>,
}

impl Shape {
    pub(super) fn overrides(&self, method: &str) -> bool {
        return self.methods.contains(method) && !self.forwarding.contains(method);
    }
}

struct ParentCall<'p> {
    method: &'p [u8],
}

impl<'ast, 'arena> Walker<'ast, 'arena, bool> for ParentCall<'_> {
    fn walk_in_static_method_call(&self, call: &'ast StaticMethodCall<'arena>, found: &mut bool) {
        if let (Expression::Parent(_), ClassLikeMemberSelector::Identifier(method)) =
            (call.class, &call.method)
            && method.value.eq_ignore_ascii_case(self.method)
        {
            *found = true;
        }
    }
}

type Shaped = (String, Option<String>, BTreeSet<String>, BTreeSet<String>);

fn parent_of(names: &ResolvedNames<'_>, class: &Class<'_>) -> Option<String> {
    return class
        .extends
        .as_ref()
        .and_then(|extends| return extends.types.first())
        .map(|parent| return text(names.get(parent)));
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
        let parent = parent_of(self.names, class);
        *found = Some(match self.here(class) {
            Some(Declared::Evaluable(location)) => Found::Here {
                location,
                enclosing: Enclosing {
                    name,
                    parent,
                    abstract_class: false,
                },
            },
            Some(Declared::Opaque) => Found::Opaque,
            None => parent.map_or(Found::Opaque, Found::Inherited),
        });
    }
}

struct Shaper<'s, 'arena> {
    names: &'s ResolvedNames<'arena>,
    class: &'s str,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Option<Shaped>> for Shaper<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, found: &mut Option<Shaped>) {
        let name = text(self.names.get(&class.name));
        if found.is_some() || !name.eq_ignore_ascii_case(self.class) {
            return;
        }
        let methods = class
            .members
            .iter()
            .filter_map(|member| {
                return match member {
                    ClassLikeMember::Method(method) => {
                        Some(String::from_utf8_lossy(method.name.value).to_ascii_lowercase())
                    }
                    _ => None,
                };
            })
            .collect();
        let forwarding = class
            .members
            .iter()
            .filter_map(|member| {
                let ClassLikeMember::Method(method) = member else {
                    return None;
                };
                let mut calls = false;
                ParentCall {
                    method: method.name.value,
                }
                .walk_method(method, &mut calls);
                return calls.then(|| {
                    return String::from_utf8_lossy(method.name.value).to_ascii_lowercase();
                });
            })
            .collect();
        *found = Some((name, parent_of(self.names, class), methods, forwarding));
    }
}

pub(super) fn display(path: &Path) -> String {
    return path.to_string_lossy().into_owned();
}

pub(super) fn normalized(path: &Path) -> PathBuf {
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

pub(super) fn wildcard(pattern: &[u8], name: &[u8]) -> bool {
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

fn parsed<R>(
    project: &Project,
    path: &Path,
    inspect: impl FnOnce(&Program<'_>, &ResolvedNames<'_>) -> R,
) -> Option<R> {
    let contents = project.read(path).ok()?;
    let file = File::ephemeral(Cow::Owned(display(path).into_bytes()), Cow::Owned(contents));
    let arena = LocalArena::new();
    let program = parse_file(&arena, &file);
    let names = NameResolver::new(&arena).resolve(program);
    return Some(inspect(program, &names));
}

pub(super) struct Resolver<'r> {
    pub(super) project: &'r Project,
    pub(super) application: &'r Application,
}

impl Resolver<'_> {
    pub(super) fn values(&self, location: &Location, frame: &Frame) -> Option<Vec<String>> {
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
            Location::Formatted(parts) => self.formatted(parts, frame)?,
            Location::Glob(pattern) => self
                .values(pattern, frame)?
                .iter()
                .flat_map(|pattern| return self.glob(pattern))
                .map(|path| return display(&path))
                .collect(),
            Location::Listing(listing) => self.listed(listing, frame)?,
            Location::Migrations(paths) => self
                .values(paths, frame)?
                .iter()
                .flat_map(|path| {
                    if is_php(path) {
                        return vec![path.clone()];
                    }
                    return self
                        .glob(&joined_path(path, MIGRATIONS))
                        .iter()
                        .map(|found| return display(found))
                        .collect();
                })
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
            Location::Parameter { position, name } => frame.argument(*position, name)?,
            Location::Environment(variable) => vec![self.project.variable(variable)?.to_owned()],
            Location::Coalesce(first, second) => match first.as_ref() {
                Location::Environment(variable) if self.project.variable(variable).is_none() => {
                    self.values(second, frame)?
                }
                other => self.values(other, frame)?,
            },
            Location::Unknown => return None,
        };
        return (values.len() <= VALUES).then_some(values);
    }

    fn formatted(&self, parts: &[Location], frame: &Frame) -> Option<Vec<String>> {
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
            if combinations.len() > VALUES {
                return None;
            }
        }
        let formats = self.values(format, frame)?;
        return formats
            .iter()
            .flat_map(|format| {
                return combinations
                    .iter()
                    .map(move |combination| return formatted(format, combination));
            })
            .collect();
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
        let found = parsed(self.project, &path, |program, names| {
            let mut found = None;
            Finder {
                names,
                class: class.trim_start_matches('\\'),
                member,
            }
            .walk_program(program, &mut found);
            return found;
        })??;
        return Some((path, found));
    }

    pub(super) fn shape(&self, class: &str) -> Option<Shape> {
        let path = self.project.class_file(class)?;
        let (name, parent, methods, forwarding) =
            parsed(self.project, &path, |program, names| {
                let mut found = None;
                Shaper {
                    names,
                    class: class.trim_start_matches('\\'),
                }
                .walk_program(program, &mut found);
                return found;
            })??;
        return Some(Shape {
            path,
            name,
            parent,
            methods,
            forwarding,
        });
    }

    pub(super) fn lineage(&self, class: &str) -> Vec<Shape> {
        let mut lineage = Vec::new();
        let mut current = Some(class.to_owned());
        while let Some(class) = current.take() {
            if lineage.len() >= DEPTH {
                break;
            }
            let Some(shape) = self.shape(&class) else {
                break;
            };
            current.clone_from(&shape.parent);
            lineage.push(shape);
        }
        return lineage;
    }

    pub(super) fn glob(&self, pattern: &str) -> Vec<PathBuf> {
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

    fn listed(&self, listing: &Listing, frame: &Frame) -> Option<Vec<String>> {
        let mut found = Vec::new();
        for directory in self.values(&listing.directory, frame)? {
            let directory = normalized(Path::new(&directory));
            let mut pending = vec![directory];
            while let Some(current) = pending.pop() {
                for child in self.project.children(&current) {
                    let Some(name) = child
                        .file_name()
                        .map(|name| return display(Path::new(name)))
                    else {
                        continue;
                    };
                    if self.project.exists(&child) {
                        let matches = listing.pattern.as_deref().is_none_or(|pattern| {
                            return wildcard(pattern.as_bytes(), name.as_bytes());
                        });
                        if matches {
                            found.push(match listing.entries {
                                Entries::Names => name,
                                Entries::Paths => display(&child),
                            });
                        }
                    } else if listing.depth == Depth::Recursive {
                        pending.push(child);
                    }
                }
            }
        }
        found.sort();
        return (found.len() <= VALUES).then_some(found);
    }

    pub(super) fn single(&self, location: &Location, directory: &Path) -> Option<PathBuf> {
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

    pub(super) fn text(&self, location: &Location, frame: &Frame) -> Option<String> {
        let values = self.values(location, frame)?;
        let [value] = values.as_slice() else {
            return None;
        };
        return Some(value.clone());
    }
}
