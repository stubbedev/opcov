use std::path::{Path, PathBuf};

use super::hash::{crc32, xxh128};
use super::strings::{after, after_last, camel, kebab, studly, trim_chars, ucfirst};

const HINT: &str = "::";
const ANONYMOUS: &str = "Illuminate\\View\\AnonymousComponent";
const DYNAMIC: &str = "Illuminate\\View\\DynamicComponent";
const ZAPS: [&str; 3] = ["\u{26A1}", "\u{26A1}\u{FE0E}", "\u{26A1}\u{FE0F}"];

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ClassShape {
    pub parameters: Vec<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Entry {
    File,
    Directory,
}

pub trait Lookup {
    fn class(&self, name: &str) -> Option<ClassShape>;
    fn entry(&self, path: &Path) -> Option<Entry>;
    fn contents(&self, path: &Path) -> Option<String>;
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ViewError {
    InvalidName(String),
    UnknownHint(String),
    NotFound(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Views {
    paths: Vec<PathBuf>,
    hints: Vec<(String, Vec<PathBuf>)>,
    extensions: Vec<String>,
}

impl Views {
    #[must_use]
    pub fn new(paths: Vec<PathBuf>) -> Self {
        return Self {
            paths,
            hints: Vec::new(),
            extensions: ["blade.php", "php", "css", "html"]
                .into_iter()
                .map(str::to_owned)
                .collect(),
        };
    }

    pub fn add_location(&mut self, path: PathBuf) {
        self.paths.push(path);
    }

    pub fn add_namespace(&mut self, namespace: &str, path: PathBuf) {
        match self
            .hints
            .iter_mut()
            .find(|(name, _)| return name == namespace)
        {
            Some((_, paths)) => paths.push(path),
            None => self.hints.push((namespace.to_owned(), vec![path])),
        }
    }

    pub fn add_extension(&mut self, extension: &str) {
        self.extensions.retain(|known| return known != extension);
        self.extensions.insert(0, extension.to_owned());
    }

    pub fn candidates(&self, name: &str) -> Result<Vec<PathBuf>, ViewError> {
        let name = name.trim_matches([' ', '\t', '\n', '\r', '\0', '\x0B']);
        let (paths, view) = if name.find(HINT).is_some_and(|position| return position > 0) {
            let segments: Vec<&str> = name.split(HINT).collect();
            let [namespace, view] = segments.as_slice() else {
                return Err(ViewError::InvalidName(name.to_owned()));
            };
            let paths = self
                .hints
                .iter()
                .find(|(hint, _)| return hint == namespace)
                .map(|(_, paths)| return paths.as_slice())
                .ok_or_else(|| return ViewError::UnknownHint((*namespace).to_owned()))?;
            (paths, *view)
        } else {
            (self.paths.as_slice(), name)
        };
        let relative = view.replace('.', "/");
        let relative = relative.as_str();
        return Ok(paths
            .iter()
            .flat_map(|path| {
                return self
                    .extensions
                    .iter()
                    .map(move |extension| return path.join(format!("{relative}.{extension}")));
            })
            .collect());
    }

    pub fn find(&self, name: &str, lookup: &dyn Lookup) -> Result<PathBuf, ViewError> {
        return self
            .candidates(name)?
            .into_iter()
            .find(|candidate| return lookup.entry(candidate).is_some())
            .ok_or_else(|| return ViewError::NotFound(name.to_owned()));
    }

    #[must_use]
    pub fn exists(&self, name: &str, lookup: &dyn Lookup) -> bool {
        return self.find(name, lookup).is_ok();
    }

    #[must_use]
    pub fn directories(&self) -> Vec<&Path> {
        return self
            .paths
            .iter()
            .chain(self.hints.iter().flat_map(|(_, paths)| return paths.iter()))
            .map(PathBuf::as_path)
            .collect();
    }

    #[must_use]
    pub fn names_of(&self, file: &Path) -> Vec<String> {
        let view_name = |base: &Path| {
            let relative = file.strip_prefix(base).ok()?.to_str()?;
            let stem = self
                .extensions
                .iter()
                .find_map(|extension| return relative.strip_suffix(&format!(".{extension}")))?;
            return (!stem.contains('.')).then(|| return stem.replace('/', "."));
        };
        let mut names: Vec<String> = self
            .paths
            .iter()
            .filter_map(|base| return view_name(base))
            .collect();
        for (hint, paths) in &self.hints {
            names.extend(
                paths
                    .iter()
                    .filter_map(|base| return view_name(base))
                    .map(|name| return format!("{hint}{HINT}{name}")),
            );
        }
        names.sort();
        names.dedup();
        return names;
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct AnonymousPath {
    path: PathBuf,
    prefix: Option<String>,
    hash: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Components {
    app_namespace: String,
    aliases: Vec<(String, String)>,
    namespaces: Vec<(String, String)>,
    anonymous_paths: Vec<AnonymousPath>,
    anonymous_namespaces: Vec<(String, String)>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ComponentTarget {
    Class(String),
    View(String),
    Mail(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ComponentError {
    MissingAlias { alias: String, component: String },
    Missing(String),
}

fn upsert(entries: &mut Vec<(String, String)>, key: &str, value: String) {
    match entries.iter_mut().find(|(known, _)| return known == key) {
        Some((_, slot)) => *slot = value,
        None => entries.push((key.to_owned(), value)),
    }
}

fn lookup_entry<'e>(entries: &'e [(String, String)], key: &str) -> Option<&'e str> {
    return entries
        .iter()
        .find(|(known, _)| return known == key)
        .map(|(_, value)| return value.as_str());
}

fn format_class_name(component: &str) -> String {
    return component
        .split('.')
        .map(|piece| return ucfirst(&camel(piece)))
        .collect::<Vec<_>>()
        .join("\\");
}

fn guess_view_name(name: &str, prefix: &str) -> String {
    let prefix = if prefix.ends_with('.') {
        prefix.to_owned()
    } else {
        format!("{prefix}.")
    };
    if name.contains(HINT) {
        return name.replacen(HINT, &format!("{HINT}{prefix}"), 1);
    }
    return format!("{prefix}{name}");
}

fn class_basename(class: &str) -> &str {
    return after_last(class, "\\");
}

impl Components {
    #[must_use]
    pub fn new(app_namespace: &str) -> Self {
        let mut components = Self {
            app_namespace: app_namespace.to_owned(),
            aliases: Vec::new(),
            namespaces: Vec::new(),
            anonymous_paths: Vec::new(),
            anonymous_namespaces: Vec::new(),
        };
        components.component("dynamic-component", Some(DYNAMIC), "");
        return components;
    }

    pub fn component(&mut self, class: &str, alias: Option<&str>, prefix: &str) {
        let (class, alias) = match alias {
            Some(alias) if alias.contains('\\') => (alias, Some(class)),
            _ => (class, alias),
        };
        let alias = alias.map_or_else(
            || {
                return class.split_once("\\View\\Components\\").map_or_else(
                    || return kebab(class_basename(class)),
                    |(_, rest)| {
                        return rest.split('\\').map(kebab).collect::<Vec<_>>().join(":");
                    },
                );
            },
            str::to_owned,
        );
        let alias = if prefix.is_empty() {
            alias
        } else {
            format!("{prefix}-{alias}")
        };
        upsert(&mut self.aliases, &alias, class.to_owned());
    }

    pub fn component_namespace(&mut self, namespace: &str, prefix: &str) {
        upsert(&mut self.namespaces, prefix, namespace.to_owned());
    }

    pub fn anonymous_component_path(
        &mut self,
        views: &mut Views,
        path: &Path,
        prefix: Option<&str>,
    ) {
        let prefix = prefix.filter(|prefix| return !prefix.is_empty());
        let key = prefix.map_or_else(|| return path.to_string_lossy().into_owned(), str::to_owned);
        let hash = xxh128(key.as_bytes());
        views.add_namespace(&hash, path.to_path_buf());
        self.anonymous_paths.push(AnonymousPath {
            path: path.to_path_buf(),
            prefix: prefix.map(str::to_owned),
            hash,
        });
    }

    pub fn anonymous_component_namespace(&mut self, directory: &str, prefix: Option<&str>) {
        let prefix = prefix.unwrap_or(directory);
        let dotted = trim_chars(&directory.replace('/', "."), ". ").to_owned();
        upsert(&mut self.anonymous_namespaces, prefix, dotted);
    }

    pub(crate) fn alias(&self, component: &str) -> Option<&str> {
        return lookup_entry(&self.aliases, component);
    }

    pub fn resolve(
        &self,
        component: &str,
        views: &Views,
        lookup: &dyn Lookup,
    ) -> Result<ComponentTarget, ComponentError> {
        if let Some(alias) = self.alias(component) {
            if lookup.class(alias).is_some() {
                return Ok(ComponentTarget::Class(alias.to_owned()));
            }
            if views.exists(alias, lookup) {
                return Ok(ComponentTarget::View(alias.to_owned()));
            }
            return Err(ComponentError::MissingAlias {
                alias: alias.to_owned(),
                component: component.to_owned(),
            });
        }
        if let Some(class) = self.class_by_namespace(component, lookup) {
            return Ok(ComponentTarget::Class(class));
        }
        let guessed = format!(
            "{}View\\Components\\{}",
            self.app_namespace,
            format_class_name(component)
        );
        if lookup.class(&guessed).is_some() {
            return Ok(ComponentTarget::Class(guessed));
        }
        let nested = format!("{guessed}\\{}", after_last(&guessed, "\\"));
        if lookup.class(&nested).is_some() {
            return Ok(ComponentTarget::Class(nested));
        }
        if let Some(view) = self
            .anonymous_by_namespace(component, views, lookup)
            .or_else(|| return self.anonymous_by_path(component, views, lookup))
        {
            return Ok(ComponentTarget::View(view));
        }
        if component.starts_with("mail::") {
            return Ok(ComponentTarget::Mail(component.to_owned()));
        }
        return Err(ComponentError::Missing(component.to_owned()));
    }

    fn class_by_namespace(&self, component: &str, lookup: &dyn Lookup) -> Option<String> {
        let segments: Vec<&str> = component.split(HINT).collect();
        let (prefix, name) = (segments.first()?, segments.get(1)?);
        let namespace = lookup_entry(&self.namespaces, prefix)?;
        let class = format!("{namespace}\\{}", format_class_name(name));
        if lookup.class(&class).is_some() {
            return Some(class);
        }
        let nested = format!("{class}\\{}", after_last(&class, "\\"));
        return lookup.class(&nested).is_some().then_some(nested);
    }

    fn anonymous_by_namespace(
        &self,
        component: &str,
        views: &Views,
        lookup: &dyn Lookup,
    ) -> Option<String> {
        let mut candidates = vec![(component.to_owned(), "components".to_owned())];
        candidates.extend(
            self.anonymous_namespaces
                .iter()
                .filter(|(prefix, _)| return component.starts_with(&format!("{prefix}{HINT}")))
                .filter(|(prefix, _)| return prefix != component)
                .cloned(),
        );
        return candidates.into_iter().find_map(|(prefix, directory)| {
            let name = after(component, &format!("{prefix}{HINT}"));
            let base = guess_view_name(name, &directory);
            let last = after_last(after_last(name, "."), ":");
            return [
                base.clone(),
                format!("{base}.index"),
                format!("{base}.{last}"),
            ]
            .into_iter()
            .find(|view| return views.exists(view, lookup));
        });
    }

    fn anonymous_by_path(
        &self,
        component: &str,
        views: &Views,
        lookup: &dyn Lookup,
    ) -> Option<String> {
        return self.anonymous_paths.iter().find_map(|path| {
            let prefixed = format!("{}{HINT}", path.prefix.as_deref().unwrap_or_default());
            if component.contains(HINT) && !component.starts_with(&prefixed) {
                return None;
            }
            let formatted = if component.starts_with(&prefixed) {
                after(component, HINT)
            } else {
                component
            };
            let base = format!("{}{HINT}{formatted}", path.hash);
            return [
                base.clone(),
                format!("{base}.index"),
                format!("{base}.{}", after_last(formatted, ".")),
            ]
            .into_iter()
            .find(|view| return views.exists(view, lookup));
        });
    }

    pub(crate) const fn anonymous_class() -> &'static str {
        return ANONYMOUS;
    }

    pub(crate) const fn dynamic_class() -> &'static str {
        return DYNAMIC;
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LivewireTarget {
    Class(String),
    MultiFile(PathBuf),
    SingleFile(PathBuf),
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct LivewireFinder {
    class_locations: Vec<String>,
    view_locations: Vec<PathBuf>,
    class_namespaces: Vec<(String, String)>,
    view_namespaces: Vec<(String, PathBuf)>,
    class_components: Vec<(String, String)>,
    view_components: Vec<(String, PathBuf)>,
}

fn normalize_class(class: &str) -> String {
    return class.trim_matches('\\').to_owned();
}

#[must_use]
pub fn strip_zaps(name: &str) -> String {
    return name
        .replace(ZAPS[2], "")
        .replace(ZAPS[1], "")
        .replace(ZAPS[0], "");
}

impl LivewireFinder {
    #[must_use]
    pub fn new(class_namespace: &str) -> Self {
        let mut finder = Self::default();
        finder.add_location(None, Some(class_namespace));
        return finder;
    }

    pub fn add_location(&mut self, view_path: Option<PathBuf>, class_namespace: Option<&str>) {
        if let Some(namespace) = class_namespace {
            self.class_locations.push(normalize_class(namespace));
        }
        if let Some(path) = view_path {
            self.view_locations.push(path);
        }
    }

    pub fn add_namespace(
        &mut self,
        namespace: &str,
        view_path: Option<PathBuf>,
        class_namespace: Option<&str>,
    ) {
        if let Some(class_namespace) = class_namespace {
            match self
                .class_namespaces
                .iter_mut()
                .find(|(known, _)| return known == namespace)
            {
                Some((_, slot)) => *slot = normalize_class(class_namespace),
                None => self
                    .class_namespaces
                    .push((namespace.to_owned(), normalize_class(class_namespace))),
            }
        }
        if let Some(path) = view_path {
            match self
                .view_namespaces
                .iter_mut()
                .find(|(known, _)| return known == namespace)
            {
                Some((_, slot)) => *slot = path,
                None => self.view_namespaces.push((namespace.to_owned(), path)),
            }
        }
    }

    pub fn add_class_component(&mut self, name: Option<&str>, class: &str) {
        let class = normalize_class(class);
        let name = name.map_or_else(
            || return format!("lw{}", crc32(class.as_bytes())),
            str::to_owned,
        );
        match self
            .class_components
            .iter_mut()
            .find(|(known, _)| return *known == name)
        {
            Some((_, slot)) => *slot = class,
            None => self.class_components.push((name, class)),
        }
    }

    pub fn add_view_component(&mut self, name: &str, path: PathBuf) {
        match self
            .view_components
            .iter_mut()
            .find(|(known, _)| return known == name)
        {
            Some((_, slot)) => *slot = path,
            None => self.view_components.push((name.to_owned(), path)),
        }
    }

    #[must_use]
    pub fn view_directories(&self) -> Vec<&Path> {
        return self
            .view_locations
            .iter()
            .chain(self.view_namespaces.iter().map(|(_, path)| return path))
            .map(PathBuf::as_path)
            .collect();
    }

    #[must_use]
    pub fn normalize_name(name: &str) -> String {
        return strip_zaps(name).replace('/', ".");
    }

    #[must_use]
    pub fn resolve(&self, name: &str, lookup: &dyn Lookup) -> Option<LivewireTarget> {
        let name = Self::normalize_name(name);
        if name.is_empty() {
            return None;
        }
        if let Some(class) = self.class_component(&name, lookup) {
            return Some(LivewireTarget::Class(class));
        }
        if let Some(path) = self.multi_file(&name, lookup) {
            return Some(LivewireTarget::MultiFile(path));
        }
        return self
            .single_file(&name, lookup)
            .map(LivewireTarget::SingleFile);
    }

    fn split(name: &str) -> (Option<&str>, &str) {
        return name
            .split_once(HINT)
            .map_or((None, name), |(namespace, rest)| {
                return (Some(namespace), rest);
            });
    }

    fn class_component(&self, name: &str, lookup: &dyn Lookup) -> Option<String> {
        let (namespace, component) = Self::split(name);
        if let Some(namespace) = namespace {
            let class_namespace = self
                .class_namespaces
                .iter()
                .find(|(known, _)| return known == namespace)
                .map(|(_, class)| return class.clone())?;
            let class = Self::class_from_name(component, &[class_namespace], lookup);
            return lookup.class(&class).is_some().then_some(class);
        }
        if let Some((_, class)) = self
            .class_components
            .iter()
            .find(|(known, _)| return known == name)
        {
            return Some(class.clone());
        }
        let class = Self::class_from_name(name, &self.class_locations, lookup);
        return lookup.class(&class).is_some().then_some(class);
    }

    fn class_from_name(name: &str, namespaces: &[String], lookup: &dyn Lookup) -> String {
        let base = name.split('.').map(studly).collect::<Vec<_>>().join("\\");
        let last = studly(after_last(name, "."));
        for namespace in namespaces {
            let candidates = [
                format!("\\{namespace}\\{base}"),
                format!("\\{namespace}\\{base}\\Index"),
                format!("\\{namespace}\\{base}\\{last}"),
            ];
            if let Some(found) = candidates
                .iter()
                .map(|candidate| return normalize_class(candidate))
                .find(|candidate| return lookup.class(candidate).is_some())
            {
                return found;
            }
        }
        return normalize_class(&base);
    }

    fn locations(&self, name: &str) -> Option<(Vec<PathBuf>, String)> {
        let (namespace, component) = Self::split(name);
        if let Some(namespace) = namespace {
            let location = self
                .view_namespaces
                .iter()
                .find(|(known, _)| return known == namespace)
                .map(|(_, path)| return path.clone())?;
            return Some((vec![location], component.to_owned()));
        }
        return Some((self.view_locations.clone(), name.to_owned()));
    }

    fn layout(location: &Path, component: &str) -> (PathBuf, String) {
        let location = PathBuf::from(location.to_string_lossy().trim_end_matches('/'));
        let (leading, trailing) =
            component
                .rsplit_once('.')
                .map_or(("", component), |(leading, trailing)| {
                    return (leading, trailing);
                });
        let directory = if leading.is_empty() {
            location
        } else {
            location.join(leading.replace('.', "/"))
        };
        return (directory, trailing.to_owned());
    }

    fn valid_single_file(path: &Path, lookup: &dyn Lookup) -> bool {
        return lookup.entry(path) == Some(Entry::File)
            && lookup
                .contents(path)
                .is_some_and(|contents| return is_single_file_component(&contents));
    }

    fn registered(&self, name: &str) -> Option<&PathBuf> {
        if Self::split(name).0.is_some() {
            return None;
        }
        return self
            .view_components
            .iter()
            .find(|(known, _)| return known == name)
            .map(|(_, path)| return path);
    }

    fn candidates(directory: &Path, trailing: &str, extension: &str) -> Vec<PathBuf> {
        let nested = directory.join(trailing);
        let mut candidates = Vec::with_capacity(12);
        candidates.extend(
            ZAPS.iter()
                .map(|zap| return directory.join(format!("{zap}{trailing}{extension}"))),
        );
        candidates.extend(
            ZAPS.iter()
                .map(|zap| return nested.join(format!("{zap}index{extension}"))),
        );
        candidates.extend(
            ZAPS.iter()
                .map(|zap| return nested.join(format!("{zap}{trailing}{extension}"))),
        );
        candidates.push(directory.join(format!("{trailing}{extension}")));
        candidates.push(nested.join(format!("index{extension}")));
        candidates.push(nested.join(format!("{trailing}{extension}")));
        return candidates;
    }

    fn search(
        &self,
        name: &str,
        extension: &str,
        registered_valid: impl Fn(&Path) -> bool,
        candidate_valid: impl Fn(&Path) -> bool,
    ) -> Option<PathBuf> {
        let registered = self.registered(name);
        if let Some(path) = registered
            && registered_valid(path)
        {
            return Some(path.clone());
        }
        let (locations, component) = self.locations(name)?;
        return locations
            .iter()
            .find_map(|location| {
                let (directory, trailing) = Self::layout(location, &component);
                return Self::candidates(&directory, &trailing, extension)
                    .into_iter()
                    .find(|candidate| return candidate_valid(candidate));
            })
            .or_else(|| return registered.cloned());
    }

    fn single_file(&self, name: &str, lookup: &dyn Lookup) -> Option<PathBuf> {
        let valid = |path: &Path| return Self::valid_single_file(path, lookup);
        return self.search(name, ".blade.php", valid, valid);
    }

    fn multi_file(&self, name: &str, lookup: &dyn Lookup) -> Option<PathBuf> {
        return self.search(
            name,
            "",
            |path| return lookup.entry(path) == Some(Entry::Directory),
            |candidate| {
                let base = candidate
                    .file_name()
                    .map_or_default(|base| return base.to_string_lossy().into_owned());
                let file = if base.contains("index") {
                    "index".to_owned()
                } else {
                    strip_zaps(&base)
                };
                return lookup.entry(candidate) == Some(Entry::Directory)
                    && lookup
                        .entry(&candidate.join(format!("{file}.php")))
                        .is_some()
                    && lookup
                        .entry(&candidate.join(format!("{file}.blade.php")))
                        .is_some();
            },
        );
    }
}

fn skip_ignored(contents: &[u8], at: usize) -> Option<usize> {
    match contents.get(at)? {
        b'\'' | b'"' => {
            let quote = *contents.get(at)?;
            let mut position = at.saturating_add(1);
            while let Some(byte) = contents.get(position) {
                if *byte == b'\\' {
                    position = position.saturating_add(2);
                    continue;
                }
                if *byte == quote {
                    return Some(position.saturating_add(1));
                }
                position = position.saturating_add(1);
            }
            return None;
        }
        _ => return None,
    }
}

fn attribute_group(contents: &[u8], at: usize) -> Option<usize> {
    if contents.get(at) != Some(&b'[') {
        return None;
    }
    let mut position = at.saturating_add(1);
    loop {
        match contents.get(position)? {
            b']' => return Some(position.saturating_add(1)),
            b'[' => position = attribute_group(contents, position)?,
            b'\'' | b'"' => position = skip_ignored(contents, position)?,
            _ => position = position.saturating_add(1),
        }
    }
}

fn is_word_byte(byte: Option<&u8>) -> bool {
    return byte.is_some_and(|byte| return byte.is_ascii_alphanumeric() || *byte == b'_');
}

fn skip_space(contents: &[u8], at: usize) -> usize {
    return contents
        .get(at..)
        .unwrap_or_default()
        .iter()
        .take_while(|byte| return b" \t\n\x0B\x0C\r".contains(byte))
        .count()
        .saturating_add(at);
}

fn new_class_at(contents: &[u8], at: usize) -> bool {
    if contents
        .get(at..)
        .is_none_or(|rest| return !rest.starts_with(b"new"))
        || is_word_byte(
            at.checked_sub(1)
                .and_then(|before| return contents.get(before)),
        )
    {
        return false;
    }
    let after_new = at.saturating_add(3);
    let mut position = skip_space(contents, after_new);
    if position == after_new {
        return false;
    }
    while contents.get(position) == Some(&b'#') {
        let Some(end) = attribute_group(contents, position.saturating_add(1)) else {
            return false;
        };
        position = skip_space(contents, end);
    }
    let end = position.saturating_add(5);
    return contents.get(position..end) == Some(b"class".as_slice())
        && !is_word_byte(contents.get(end));
}

#[must_use]
pub fn is_single_file_component(contents: &str) -> bool {
    let bytes = contents.as_bytes();
    let Some(open) = super::text::find(bytes, b"<?php", 0) else {
        return false;
    };
    return (open.saturating_add(5)..bytes.len()).any(|at| return new_class_at(bytes, at));
}
