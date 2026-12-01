use std::borrow::Cow;
use std::collections::BTreeSet;
use std::io;
use std::path::{Path, PathBuf};

use mago_allocator::LocalArena;
use mago_database::file::File;
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;

mod collect;
mod location;
mod resolve;
mod wiring;

pub(crate) use collect::{CallSite, Inclusion, Loading, Loads, calls, loads, may_include};
use collect::{Loaded, Receiver};
use location::{BOOTSTRAP_DIRECTORY, Owner, Root};
use resolve::{Frame, Resolver, display, normalized};
pub(crate) use wiring::Application;
use wiring::{Base, Wiring, WiringReader};

use super::{Overlaid, Project};
use crate::members::Lines;

pub(crate) const BOOTSTRAP: &str = "bootstrap/app.php";
pub(crate) const APP_BASE_PATH: &str = "APP_BASE_PATH";
const PROVIDERS: &str = "providers.php";
const COMPOSER_MANIFEST: &str = "composer.json";
const LARAVEL_DIRECTORY: &str = ".laravel";
const SERVICE_PROVIDER: &str = "Illuminate\\Support\\ServiceProvider";
const FRAMEWORK: &str = "Illuminate\\";
const MIGRATIONS: &str = "*_*.php";
const DEPTH: usize = 8;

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

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Provided {
    pub(crate) file: PathBuf,
    pub(crate) late: String,
    pub(crate) inclusions: Vec<Inclusion>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Registration {
    Views,
    Namespace,
    Location,
    AnonymousComponents,
    Livewire,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct ViewPath {
    pub(crate) registration: Registration,
    pub(crate) namespace: Option<String>,
    pub(crate) directory: PathBuf,
}

pub(crate) type Setting = Vec<(Option<String>, Option<Vec<String>>)>;

fn same_class(left: &str, right: &str) -> bool {
    return left
        .trim_start_matches('\\')
        .eq_ignore_ascii_case(right.trim_start_matches('\\'));
}

fn reaches(
    resolver: &Resolver<'_>,
    site: &CallSite,
    inclusion: &Inclusion,
    late: Option<&str>,
) -> Option<String> {
    let enclosing = inclusion.enclosing.as_ref()?;
    let method = inclusion.method.as_deref()?;
    if !site.method.eq_ignore_ascii_case(method) {
        return None;
    }
    let start = match &site.receiver {
        Receiver::Class(Owner::Named(named)) => named.clone(),
        Receiver::Class(Owner::Own | Owner::Late) => site.caller.as_ref()?.name.clone(),
        Receiver::Class(Owner::Parent) => site.caller.as_ref()?.parent.clone()?,
        Receiver::Unknown => {
            return Some(late.map_or_else(|| return enclosing.name.clone(), str::to_owned));
        }
    };
    let mut current = start.clone();
    for _ in 0..DEPTH {
        if same_class(&current, &enclosing.name) {
            return Some(start);
        }
        let shape = resolver.shape(&current)?;
        if shape.methods.contains(&method.to_ascii_lowercase()) {
            return None;
        }
        current = shape.parent?;
    }
    return None;
}

impl Project {
    pub(crate) fn variable(&self, name: &str) -> Option<&str> {
        return (name == APP_BASE_PATH)
            .then_some(self.app_base_path.as_deref())
            .flatten();
    }

    const fn resolver<'r>(&'r self, application: &'r Application) -> Resolver<'r> {
        return Resolver {
            project: self,
            application,
        };
    }

    pub(crate) fn application(&self) -> io::Result<Option<Application>> {
        let path = self.root.join(BOOTSTRAP);
        let contents = match self.read(&path) {
            Ok(contents) => contents,
            Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
            Err(error) => return Err(error),
        };
        let file = File::ephemeral(Cow::Borrowed(BOOTSTRAP.as_bytes()), Cow::Owned(contents));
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
        let inferred = self.variable(APP_BASE_PATH).map_or_else(
            || return self.root.clone(),
            |base| return normalized(Path::new(base)),
        );
        let mut application = Application::conventional(&inferred);
        let directory = self.root.join(BOOTSTRAP_DIRECTORY);
        if let Some((line, Base::Given(base))) = &wiring.configure {
            match self.resolver(&application).single(base, &directory) {
                Some(base) => application = Application::conventional(&base),
                None => application.unresolved.push(*line),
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
            let resolved = self.resolver(&application).single(location, &directory);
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
        let migrations = application.migrations().join(MIGRATIONS);
        scripts.extend(self.resolver(application).glob(&display(&migrations)));
        scripts.retain(|script| return self.holds_script(script));
        scripts.sort();
        scripts.dedup();
        return scripts;
    }

    pub(crate) fn holds_script(&self, path: &Path) -> bool {
        return path.starts_with(&self.root);
    }

    fn files(&self, values: &[String]) -> Vec<PathBuf> {
        let files: BTreeSet<PathBuf> = values
            .iter()
            .map(|value| return normalized(Path::new(value)))
            .filter(|path| return path.is_absolute() && self.exists(path))
            .collect();
        return files.into_iter().collect();
    }

    fn evaluated(
        &self,
        application: &Application,
        inclusion: &Inclusion,
        frame: &Frame,
    ) -> Resolved {
        return self
            .resolver(application)
            .values(&inclusion.location, frame)
            .map_or(Resolved::Unknown, |values| {
                return Resolved::Files(self.files(&values));
            });
    }

    pub(crate) fn resolve(
        &self,
        application: &Application,
        includer: &Path,
        inclusion: &Inclusion,
        late: Option<&str>,
    ) -> Resolved {
        let Some(frame) = Frame::of(includer, inclusion.enclosing.as_ref(), late) else {
            return Resolved::Unknown;
        };
        return self.evaluated(application, inclusion, &frame);
    }

    pub(crate) fn resolve_views(
        &self,
        application: &Application,
        includer: &Path,
        inclusion: &Inclusion,
        late: Option<&str>,
    ) -> Option<Vec<ViewPath>> {
        let (registration, namespace) = match &inclusion.loaded {
            Loaded::Scripts => return Some(Vec::new()),
            Loaded::Views { namespace } => (Registration::Views, namespace),
            Loaded::ViewNamespace { namespace } => (Registration::Namespace, namespace),
            Loaded::ViewLocation => (Registration::Location, &location::Location::Unknown),
            Loaded::AnonymousComponents { prefix } => (Registration::AnonymousComponents, prefix),
            Loaded::LivewireViews { namespace } => (Registration::Livewire, namespace),
        };
        let frame = Frame::of(includer, inclusion.enclosing.as_ref(), late)?;
        let resolver = self.resolver(application);
        let directories = resolver.values(&inclusion.location, &frame)?;
        let namespace = match namespace {
            location::Location::Unknown => None,
            other => Some(resolver.text(other, &frame)?),
        };
        return Some(
            directories
                .iter()
                .map(|directory| return normalized(Path::new(directory)))
                .filter(|directory| return self.directory_exists(directory))
                .map(|directory| {
                    return ViewPath {
                        registration,
                        namespace: namespace.clone(),
                        directory,
                    };
                })
                .collect(),
        );
    }

    pub(crate) fn resolve_called(
        &self,
        application: &Application,
        includer: &Path,
        inclusion: &Inclusion,
        calls: &[(PathBuf, CallSite)],
        late: Option<&str>,
        unique: bool,
    ) -> Called {
        let mut called = Called::default();
        let resolver = self.resolver(application);
        for (caller, site) in calls {
            let Some(late) = reaches(&resolver, site, inclusion, late) else {
                continue;
            };
            let certain = unique || matches!(site.receiver, Receiver::Class(_));
            let frame = Frame::of(caller, site.caller.as_ref(), None).and_then(|outer| {
                let arguments = site
                    .arguments
                    .iter()
                    .map(|(name, argument)| {
                        return (name.clone(), resolver.values(argument, &outer));
                    })
                    .collect();
                let mut frame = Frame::of(includer, inclusion.enclosing.as_ref(), Some(&late))?;
                frame.arguments = arguments;
                return Some(frame);
            });
            match frame.map(|frame| return self.evaluated(application, inclusion, &frame)) {
                Some(Resolved::Files(files)) => {
                    called.matched = true;
                    called.files.extend(files);
                }
                Some(Resolved::Unknown) | None if certain => {
                    called.matched = true;
                    called.unresolved.push((caller.clone(), site.line));
                }
                Some(Resolved::Unknown) | None => {}
            }
        }
        called.files.sort();
        called.files.dedup();
        called.unresolved.sort();
        called.unresolved.dedup();
        return called;
    }

    pub(crate) fn is_provider(&self, application: &Application, class: &str) -> bool {
        return self
            .resolver(application)
            .lineage(class)
            .iter()
            .any(|shape| return same_class(&shape.name, SERVICE_PROVIDER));
    }

    pub(crate) fn provided<'p>(
        &self,
        application: &Application,
        registered: impl Iterator<Item = &'p str>,
    ) -> Vec<Provided> {
        let resolver = self.resolver(application);
        let mut candidates: Vec<&str> = registered.collect();
        candidates.sort_unstable();
        candidates.dedup();
        let mut provided = Vec::new();
        for provider in candidates {
            let lineage = resolver.lineage(provider);
            if !lineage
                .iter()
                .any(|shape| return same_class(&shape.name, SERVICE_PROVIDER))
            {
                continue;
            }
            for (position, shape) in lineage
                .iter()
                .enumerate()
                .take_while(|(_, shape)| return !shape.name.starts_with(FRAMEWORK))
            {
                let below = lineage.get(..position).unwrap_or_default();
                let Ok(contents) = self.read(&shape.path) else {
                    continue;
                };
                let file = File::ephemeral(
                    Cow::Owned(display(&shape.path).into_bytes()),
                    Cow::Owned(contents),
                );
                let arena = LocalArena::new();
                let program = parse_file(&arena, &file);
                let names = NameResolver::new(&arena).resolve(program);
                let inclusions = loads(&file, program, &names)
                    .inclusions
                    .into_iter()
                    .filter(|inclusion| {
                        let declared_here = inclusion.enclosing.as_ref().is_some_and(|enclosing| {
                            return same_class(&enclosing.name, &shape.name);
                        });
                        let runs = inclusion.within.as_deref().is_none_or(|method| {
                            return !below.iter().any(|lower| return lower.overrides(method));
                        });
                        return declared_here && runs;
                    })
                    .collect();
                provided.push(Provided {
                    file: shape.path.clone(),
                    late: provider.to_owned(),
                    inclusions,
                });
            }
        }
        return provided;
    }

    pub(crate) fn setting(
        &self,
        application: &Application,
        file: &Path,
        key: &str,
    ) -> io::Result<Option<Setting>> {
        let contents = match self.read(file) {
            Ok(contents) => contents,
            Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
            Err(error) => return Err(error),
        };
        let parsed = File::ephemeral(Cow::Owned(display(file).into_bytes()), Cow::Owned(contents));
        let arena = LocalArena::new();
        let program = parse_file(&arena, &parsed);
        let names = NameResolver::new(&arena).resolve(program);
        let Some(frame) = Frame::of(file, None, None) else {
            return Ok(None);
        };
        let resolver = self.resolver(application);
        let reader = location::Reader {
            names: &names,
            bound: &[],
        };
        let Some(value) = location::configured(program, key) else {
            return Ok(None);
        };
        let evaluated = |expression: &mago_syntax::cst::Expression<'_>| {
            return resolver.values(&reader.location(expression), &frame);
        };
        let Some(elements) = location::array_elements(value) else {
            return Ok(Some(vec![(None, evaluated(value))]));
        };
        return Ok(Some(
            elements
                .iter()
                .filter_map(|element| {
                    return match element {
                        mago_syntax::cst::ArrayElement::Value(element) => {
                            Some((None, evaluated(element.value)))
                        }
                        mago_syntax::cst::ArrayElement::KeyValue(element) => Some((
                            crate::syntax::string_literal(element.key),
                            evaluated(element.value),
                        )),
                        mago_syntax::cst::ArrayElement::Variadic(element) => {
                            Some((None, evaluated(element.value)))
                        }
                        mago_syntax::cst::ArrayElement::Missing(_) => None,
                    };
                })
                .collect(),
        ));
    }

    pub(crate) fn app_namespace(&self, application: &Application) -> Option<String> {
        let manifest: serde_json::Value =
            serde_json::from_slice(&self.read(&self.root.join(COMPOSER_MANIFEST)).ok()?).ok()?;
        let app = normalized(application.app());
        return manifest
            .get("autoload")?
            .get("psr-4")?
            .as_object()?
            .iter()
            .find(|(_, paths)| {
                let choices: Vec<&serde_json::Value> = match paths {
                    serde_json::Value::Array(choices) => choices.iter().collect(),
                    other => vec![other],
                };
                return choices
                    .into_iter()
                    .filter_map(serde_json::Value::as_str)
                    .any(|choice| {
                        return normalized(&application.base().join(choice)) == app;
                    });
            })
            .map(|(namespace, _)| return namespace.clone());
    }

    pub(crate) fn config_file(application: &Application, name: &str) -> PathBuf {
        return application.config().join(format!("{name}.php"));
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
