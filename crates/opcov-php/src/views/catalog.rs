use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::path::{Path, PathBuf};
use std::sync::OnceLock;

use mago_analyzer::settings::Settings as Analysis;
use mago_codex::metadata::CodebaseMetadata;
use mago_database::file::File;
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use super::data::ViewData;
use super::environment::{Inputs, Shapes, Wired, wire};
use super::registrations::{Composer, ViewHooks};
use super::template::{Mount, Mounted, PROLOGUE, Segment, Template};
use crate::blade::{
    CompileError, Compiled, ComponentTarget, Environment, LivewireName, LivewireTarget, Lookup,
    compile as compile_template,
};
use crate::consumers::Untyped;
use crate::index::IndexError;
use crate::laravel::matches_pattern;
use crate::project::{Application, Project, ViewPath};

const EXTENSION: &str = ".blade.php";
const SEPARATOR: &str = "?>";
const DEPTH: usize = 32;

#[derive(Debug, Default)]
pub(crate) struct Catalog {
    templates: HashMap<String, Template>,
    edges: BTreeMap<String, BTreeSet<String>>,
    composers: Vec<Composer>,
    directories: Vec<PathBuf>,
    data: OnceLock<ViewData>,
}

#[derive(Default)]
pub(crate) struct Compilation {
    pub(crate) files: Vec<File>,
    pub(crate) catalog: Catalog,
    pub(crate) untyped: Vec<Untyped>,
}

impl Catalog {
    pub(crate) fn template(&self, path: &str) -> Option<&Template> {
        return self.templates.get(path);
    }

    pub(crate) fn data(&self, collect: impl FnOnce() -> ViewData) -> &ViewData {
        return self.data.get_or_init(collect);
    }

    pub(crate) fn holds(&self, path: &Path) -> bool {
        return path
            .file_name()
            .and_then(|name| return name.to_str())
            .is_some_and(|name| return name.ends_with(EXTENSION))
            && self
                .directories
                .iter()
                .any(|directory| return path.starts_with(directory));
    }

    pub(crate) fn directories(&self) -> &[PathBuf] {
        return &self.directories;
    }

    pub(crate) fn templates(&self) -> usize {
        return self.templates.len();
    }

    pub(crate) fn composers(&self) -> &[Composer] {
        return &self.composers;
    }

    fn closure(&self, name: &str) -> BTreeSet<&str> {
        let mut seen: BTreeSet<&str> = BTreeSet::new();
        let mut pending: Vec<&str> = vec![name];
        while let Some(current) = pending.pop() {
            for next in self.edges.get(current).into_iter().flatten() {
                if seen.insert(next.as_str()) {
                    pending.push(next);
                }
            }
        }
        return seen;
    }

    pub(crate) fn rendering(&self, pattern: &str) -> Vec<String> {
        return self
            .edges
            .keys()
            .filter(|name| {
                return self
                    .closure(name)
                    .iter()
                    .any(|rendered| return matches_pattern(pattern, rendered));
            })
            .cloned()
            .collect();
    }
}

fn logical(root: &Path, path: &Path) -> String {
    return path
        .strip_prefix(root)
        .unwrap_or(path)
        .to_string_lossy()
        .into_owned();
}

fn templates_under(
    project: &Project,
    directory: &Path,
    depth: usize,
    found: &mut BTreeSet<PathBuf>,
) {
    if depth > DEPTH {
        return;
    }
    for child in project.children(directory) {
        let is_template = child
            .file_name()
            .and_then(|name| return name.to_str())
            .is_some_and(|name| return name.ends_with(EXTENSION));
        if is_template && project.exists(&child) {
            found.insert(child);
        } else if child.is_dir() {
            templates_under(project, &child, depth.saturating_add(1), found);
        }
    }
}

struct Built {
    path: PathBuf,
    compiled: Compiled,
}

fn compile_one(
    project: &Project,
    path: &Path,
    environment: &Environment,
    lookup: &dyn Lookup,
) -> Result<Result<Compiled, String>, IndexError> {
    let bytes = project.read(path).map_err(|error| {
        return IndexError::Read {
            path: path.to_path_buf(),
            error,
        };
    })?;
    let Ok(template) = String::from_utf8(bytes) else {
        return Ok(Err(
            "the template is not valid UTF-8, so it is not compiled".to_owned(),
        ));
    };
    let display = path.to_string_lossy();
    return Ok(
        compile_template(&template, Some(&display), environment, lookup).map_err(
            |error: CompileError| return format!("the template does not compile: {error}"),
        ),
    );
}

fn contents(compiled: &Compiled) -> (Vec<u8>, Vec<Segment>) {
    let mut contents = PROLOGUE.as_bytes().to_vec();
    let mut segments = vec![Segment {
        start: contents.len(),
        compiled: compiled.clone(),
    }];
    contents.extend_from_slice(compiled.php().as_bytes());
    for island in compiled.islands() {
        contents.extend_from_slice(SEPARATOR.as_bytes());
        segments.push(Segment {
            start: contents.len(),
            compiled: island.compiled.clone(),
        });
        contents.extend_from_slice(island.compiled.php().as_bytes());
    }
    return (contents, segments);
}

struct Linking<'a> {
    environment: &'a Environment,
    lookup: &'a dyn Lookup,
    names: BTreeMap<PathBuf, Vec<String>>,
    class_views: ClassViews,
}

impl Linking<'_> {
    fn class_views(&self, class: &str) -> impl Iterator<Item = &String> {
        return self
            .class_views
            .get(&class.to_ascii_lowercase())
            .into_iter()
            .flat_map(|(_, views)| return views.iter());
    }

    fn livewire(&self, name: &str) -> Option<LivewireTarget> {
        return self
            .environment
            .livewire
            .as_ref()?
            .finder
            .resolve(name, self.lookup);
    }

    fn path_names(&self, path: &Path) -> impl Iterator<Item = &String> {
        return self.names.get(path).into_iter().flatten();
    }

    fn rendered(&self, compiled: &Compiled, mounts: &mut Vec<Mount>) -> BTreeSet<String> {
        let mut rendered: BTreeSet<String> = BTreeSet::new();
        let references = compiled.references();
        for view in &references.views {
            rendered.extend(view.names.iter().cloned());
        }
        for component in &references.components {
            match &component.target {
                ComponentTarget::View(name) => {
                    rendered.insert(name.clone());
                }
                ComponentTarget::Class(class) => {
                    rendered.extend(self.class_views(class).cloned());
                }
                ComponentTarget::Mail(_) => {}
            }
        }
        for livewire in &references.livewire {
            let LivewireName::Literal(name) = &livewire.component else {
                mounts.push(Mount {
                    line: livewire.location.line,
                    mounted: Mounted::Dynamic,
                });
                continue;
            };
            match self.livewire(name) {
                Some(LivewireTarget::Class(class)) => {
                    rendered.extend(self.class_views(&class).cloned());
                    mounts.push(Mount {
                        line: livewire.location.line,
                        mounted: Mounted::Class(class),
                    });
                }
                Some(LivewireTarget::MultiFile(path) | LivewireTarget::SingleFile(path)) => {
                    rendered.extend(self.path_names(&path).cloned());
                }
                None => {}
            }
        }
        return rendered;
    }
}

fn directories(project: &Project, environment: &Environment) -> Vec<PathBuf> {
    let mut directories: Vec<PathBuf> = environment
        .views
        .directories()
        .into_iter()
        .map(Path::to_path_buf)
        .collect();
    if let Some(livewire) = &environment.livewire {
        directories.extend(
            livewire
                .finder
                .view_directories()
                .into_iter()
                .map(Path::to_path_buf),
        );
    }
    let root = project.root();
    directories
        .retain(|directory| return directory.starts_with(root) && !project.is_vendored(directory));
    directories.sort();
    directories.dedup();
    return directories;
}

fn discovered(project: &Project, directories: &[PathBuf]) -> Vec<PathBuf> {
    let mut found: BTreeSet<PathBuf> = BTreeSet::new();
    for directory in directories {
        templates_under(project, directory, 0, &mut found);
    }
    found.retain(|path| return !project.is_vendored(path));
    return found.into_iter().collect();
}

fn compiled_all(
    project: &Project,
    environment: &Environment,
    directories: &[PathBuf],
    lookup: &(dyn Lookup + Sync),
    untyped: &mut Vec<Untyped>,
) -> Result<Vec<Built>, IndexError> {
    let found = discovered(project, directories);
    let results: Vec<(PathBuf, Result<Compiled, String>)> = found
        .par_iter()
        .map(|path| {
            return compile_one(project, path, environment, lookup)
                .map(|result| return (path.clone(), result));
        })
        .collect::<Result<_, _>>()?;
    let mut compiled: Vec<Built> = Vec::with_capacity(results.len());
    for (path, result) in results {
        match result {
            Ok(template) => compiled.push(Built {
                path,
                compiled: template,
            }),
            Err(error) => untyped.push(Untyped {
                path: logical(project.root(), &path),
                error,
            }),
        }
    }
    return Ok(compiled);
}

type ClassViews = BTreeMap<String, (String, BTreeSet<String>)>;

fn class_views(
    hooks: &ViewHooks,
    environment: &Environment,
    livewire_views: Option<&Path>,
    names: &BTreeMap<PathBuf, Vec<String>>,
    lookup: &dyn Lookup,
) -> ClassViews {
    let mut class_views: ClassViews = BTreeMap::new();
    for render in hooks.renders() {
        class_views
            .entry(render.class.to_ascii_lowercase())
            .or_insert_with(|| return (render.class.clone(), BTreeSet::new()))
            .1
            .extend(render.views.iter().cloned());
    }
    let (Some(livewire), Some(view_path)) = (&environment.livewire, livewire_views) else {
        return class_views;
    };
    let rendering: BTreeSet<String> = class_views.keys().cloned().collect();
    for (path, own) in names {
        let Some(name) = path
            .strip_prefix(view_path)
            .ok()
            .and_then(|relative| return relative.to_str())
            .and_then(|relative| return relative.strip_suffix(EXTENSION))
            .map(|relative| return relative.replace('/', "."))
        else {
            continue;
        };
        let Some(LivewireTarget::Class(class)) = livewire.finder.resolve(&name, lookup) else {
            continue;
        };
        let key = class.to_ascii_lowercase();
        if rendering.contains(&key) {
            continue;
        }
        class_views
            .entry(key)
            .or_insert_with(|| return (class.clone(), BTreeSet::new()))
            .1
            .extend(own.iter().cloned());
    }
    return class_views;
}

fn catalogued(
    root: &Path,
    linking: &Linking<'_>,
    hooks: &ViewHooks,
    compiled: Vec<Built>,
) -> (Catalog, Vec<File>) {
    let mut catalog = Catalog {
        composers: hooks.composers().to_vec(),
        ..Catalog::default()
    };
    let mut files = Vec::with_capacity(compiled.len());
    for Built { path, compiled } in compiled {
        let mut mounts = Vec::new();
        let mut rendered = linking.rendered(&compiled, &mut mounts);
        for island in compiled.islands() {
            rendered.extend(linking.rendered(&island.compiled, &mut mounts));
        }
        let own: Vec<String> = linking.path_names(&path).cloned().collect();
        for name in &own {
            catalog
                .edges
                .entry(name.clone())
                .or_default()
                .extend(rendered.iter().cloned());
        }
        let owners: Vec<String> = linking
            .class_views
            .values()
            .filter(|(_, views)| return own.iter().any(|name| return views.contains(name)))
            .map(|(class, _)| return class.clone())
            .collect();
        let (bytes, segments) = contents(&compiled);
        let name = logical(root, &path);
        catalog.templates.insert(
            name.clone(),
            Template {
                segments,
                names: own,
                owners,
                mounts,
            },
        );
        files.push(File::ephemeral(
            Cow::Owned(name.into_bytes()),
            Cow::Owned(bytes),
        ));
    }
    return (catalog, files);
}

pub(crate) fn compile(
    project: &Project,
    application: &Application,
    analysis: &Analysis,
    hooks: &ViewHooks,
    paths: &[ViewPath],
    providers: &[String],
    metadata: &[&CodebaseMetadata],
) -> Result<Compilation, IndexError> {
    let Wired {
        environment,
        livewire_views,
        invalid,
        unevaluated,
    } = wire(&Inputs {
        project,
        application,
        hooks,
        paths,
        providers,
    })?;
    let mut untyped: Vec<Untyped> = invalid
        .iter()
        .map(|error| {
            return Untyped {
                path: String::new(),
                error: format!("a registered Blade directive is rejected by Laravel: {error}"),
            };
        })
        .chain(unevaluated)
        .collect();
    let lookup = Shapes::new(project, analysis, metadata);
    let directories = directories(project, &environment);
    let compiled = compiled_all(project, &environment, &directories, &lookup, &mut untyped)?;
    let names: BTreeMap<PathBuf, Vec<String>> = compiled
        .iter()
        .map(|template| {
            return (
                template.path.clone(),
                environment.views.names_of(&template.path),
            );
        })
        .collect();
    let class_views = class_views(
        hooks,
        &environment,
        livewire_views.as_deref(),
        &names,
        &lookup,
    );
    let linking = Linking {
        environment: &environment,
        lookup: &lookup,
        names,
        class_views,
    };
    let (mut catalog, files) = catalogued(project.root(), &linking, hooks, compiled);
    catalog.directories = directories;
    return Ok(Compilation {
        files,
        catalog,
        untyped,
    });
}
