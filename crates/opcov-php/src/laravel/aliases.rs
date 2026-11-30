use std::borrow::Cow;
use std::path::Path;

use mago_allocator::LocalArena;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArrayElement, ClassLikeMemberSelector, Expression, KeyValueArrayElement, Method,
    StaticMethodCall,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;

use crate::index::{IndexError, load};
use crate::project::Project;
use crate::syntax::{class_constant, string_literal};

const CONFIG: &str = "config/app.php";
const FACADE: &str = "vendor/laravel/framework/src/Illuminate/Support/Facades/Facade.php";
const SECTION: &str = "aliases";
const DEFAULTS: &[u8] = b"defaultAliases";
const STUB: &[u8] = b"<laravel class aliases>";
const APPLICATION: &str = "vendor/laravel/framework/src/Illuminate/Foundation/Application.php";
const CORE_ALIASES: &[u8] = b"registerCoreContainerAliases";
const ALIAS_LOADER: &str = "Illuminate\\Foundation\\AliasLoader";
const FACADE_STUB: &str = "stubs/facade.stub";
pub(super) const REAL_TIME_NAMESPACE: &str = "Facades\\";
const STUB_NAMESPACE: &str = "DummyNamespace";
const STUB_CLASS: &str = "DummyClass";
const STUB_TARGET: &str = "DummyTarget";
const NAMESPACE_SEPARATOR: char = '\\';

#[derive(Default)]
struct Pairs {
    found: Vec<(String, String)>,
    section: Option<Span>,
    uses_defaults: bool,
    in_defaults: bool,
}

#[derive(Clone, Copy)]
enum Source {
    Config,
    Defaults,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
    source: Source,
}

const fn contains(outer: Span, inner: Span) -> bool {
    return outer.start.offset <= inner.start.offset && inner.end.offset <= outer.end.offset;
}

impl<'ast, 'arena> Walker<'ast, 'arena, Pairs> for Collector<'_, 'arena> {
    fn walk_in_method(&self, method: &'ast Method<'arena>, pairs: &mut Pairs) {
        pairs.in_defaults =
            matches!(self.source, Source::Defaults) && method.name.value == DEFAULTS;
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, pairs: &mut Pairs) {
        pairs.in_defaults = false;
    }

    fn walk_in_key_value_array_element(
        &self,
        element: &'ast KeyValueArrayElement<'arena>,
        pairs: &mut Pairs,
    ) {
        let key = string_literal(element.key);
        if matches!(self.source, Source::Config)
            && pairs.section.is_none()
            && key.as_deref() == Some(SECTION)
        {
            pairs.section = Some(element.value.span());
            return;
        }
        let inside = pairs.in_defaults
            || pairs
                .section
                .is_some_and(|section| return contains(section, element.span()));
        if let (true, Some(alias), Some(class)) =
            (inside, key, class_constant(self.names, element.value))
        {
            pairs.found.push((alias, class));
        }
    }

    fn walk_in_static_method_call(&self, call: &'ast StaticMethodCall<'arena>, pairs: &mut Pairs) {
        let calls_defaults = matches!(&call.method, ClassLikeMemberSelector::Identifier(identifier) if identifier.value == DEFAULTS);
        if calls_defaults
            && pairs
                .section
                .is_some_and(|section| return contains(section, call.span()))
        {
            pairs.uses_defaults = true;
        }
    }
}

fn vendored(root: &Path, relative: &str) -> Result<Option<File>, IndexError> {
    let path = root.join(relative);
    let content = match std::fs::read(&path) {
        Ok(content) => content,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(IndexError::Read { path, error }),
    };
    return Ok(Some(File::ephemeral(
        Cow::Owned(relative.as_bytes().to_vec()),
        Cow::Owned(content),
    )));
}

fn pairs_in(root: &Path, relative: &str, source: Source) -> Result<Pairs, IndexError> {
    let mut pairs = Pairs::default();
    if let Some(file) = vendored(root, relative)? {
        walk(&file, |names, program| {
            Collector { names, source }.walk_program(program, &mut pairs);
        });
    }
    return Ok(pairs);
}

fn walk(file: &File, inspect: impl FnOnce(&ResolvedNames<'_>, &mago_syntax::cst::Program<'_>)) {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = mago_names::resolver::NameResolver::new(&arena).resolve(program);
    inspect(&names, program);
}

pub(crate) fn stub(root: &Path) -> Result<File, IndexError> {
    let configured = pairs_in(root, CONFIG, Source::Config)?;
    let mut aliases = if configured.uses_defaults {
        pairs_in(root, FACADE, Source::Defaults)?.found
    } else {
        Vec::new()
    };
    aliases.extend(configured.found);
    let mut bound: Vec<String> = core_container_aliases(root)?
        .into_iter()
        .map(|(class, _)| return class)
        .collect();
    bound.sort();
    bound.dedup();
    let source: String = std::iter::once(String::from("<?php\n"))
        .chain(aliases.into_iter().map(|(alias, class)| {
            return format!("class_alias(\\{class}::class, '{alias}');\n");
        }))
        .chain(
            bound
                .into_iter()
                .map(|class| return format!("\\{class}::class;\n")),
        )
        .collect();
    return Ok(File::ephemeral(
        Cow::Borrowed(STUB),
        Cow::Owned(source.into_bytes()),
    ));
}

#[derive(Default)]
struct CoreAliases {
    found: Vec<(String, String)>,
    inside: bool,
}

struct CoreCollector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, CoreAliases> for CoreCollector<'_, 'arena> {
    fn walk_in_method(&self, method: &'ast Method<'arena>, aliases: &mut CoreAliases) {
        aliases.inside = method.name.value.eq_ignore_ascii_case(CORE_ALIASES);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, aliases: &mut CoreAliases) {
        aliases.inside = false;
    }

    fn walk_in_key_value_array_element(
        &self,
        element: &'ast KeyValueArrayElement<'arena>,
        aliases: &mut CoreAliases,
    ) {
        if !aliases.inside {
            return;
        }
        let (Some(key), Expression::Array(classes)) = (string_literal(element.key), element.value)
        else {
            return;
        };
        for class in &classes.elements {
            if let ArrayElement::Value(class) = class
                && let Some(class) = class_constant(self.names, class.value)
            {
                aliases.found.push((class, key.clone()));
            }
        }
    }
}

fn read(project: &Project, path: &Path) -> Result<Option<File>, IndexError> {
    return match load(project, path) {
        Ok(file) => Ok(Some(file)),
        Err(IndexError::Read { error, .. }) if error.kind() == std::io::ErrorKind::NotFound => {
            Ok(None)
        }
        Err(error) => Err(error),
    };
}

pub(super) fn core_container_aliases(root: &Path) -> Result<Vec<(String, String)>, IndexError> {
    let mut aliases = CoreAliases::default();
    if let Some(file) = vendored(root, APPLICATION)? {
        walk(&file, |names, program| {
            CoreCollector { names }.walk_program(program, &mut aliases);
        });
    }
    return Ok(aliases.found);
}

pub(crate) fn real_time_facade(project: &Project, class: &str) -> Result<Option<File>, IndexError> {
    let Some(target) = class.strip_prefix(REAL_TIME_NAMESPACE) else {
        return Ok(None);
    };
    let Some(loader) = project.class_file(ALIAS_LOADER) else {
        return Ok(None);
    };
    let Some(stub) = loader
        .parent()
        .map(|directory| return directory.join(FACADE_STUB))
    else {
        return Ok(None);
    };
    let Some(stub) = read(project, &stub)? else {
        return Ok(None);
    };
    let (namespace, name) = class
        .rsplit_once(NAMESPACE_SEPARATOR)
        .unwrap_or(("", class));
    let source = String::from_utf8_lossy(stub.contents.as_ref())
        .replace(STUB_NAMESPACE, namespace)
        .replace(STUB_CLASS, name)
        .replace(STUB_TARGET, target);
    return Ok(Some(File::ephemeral(
        Cow::Owned(format!("<laravel real-time facade {class}>").into_bytes()),
        Cow::Owned(source.into_bytes()),
    )));
}
