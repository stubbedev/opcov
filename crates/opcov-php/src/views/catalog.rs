use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::path::{Path, PathBuf};

use mago_allocator::LocalArena;
use mago_analyzer::settings::Settings as Analysis;
use mago_codex::get_anonymous_class_name;
use mago_codex::metadata::CodebaseMetadata;
use mago_database::file::File;
use mago_span::{HasSpan, Span};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use super::LIVEWIRE_COMPONENT;
use super::data::{Flow, Passed, ViewData, each, passed};
use super::environment::{Inputs, Shapes, Wired, wire};
use super::registrations::{Composer, ViewHooks};
use super::template::{ClassPortion, Mount, Mounted, PROLOGUE, Segment, Template};
use crate::analysis::{Analyses, Context};
use crate::blade::{
    AttributeValue, CompileError, Compiled, ComponentTarget, Environment, Inclusion, LivewireName,
    LivewireTarget, Lookup, camel, compile as compile_template, is_single_file_component,
    strip_zaps,
};
use crate::consumers::Untyped;
use crate::hierarchy::Hierarchy;
use crate::index::{IndexError, Source, load};
use crate::laravel::matches_pattern;
use crate::laravel::returned_entries;
use crate::members::Member;
use crate::parallel::Memo;
use crate::project::{Application, Project, ViewPath};
use crate::target::{Kind, Target};

const EXTENSION: &str = ".blade.php";
const GET_LISTENERS: &str = "getListeners";
const LIVEWIRE_NAMESPACE: &str = "Livewire\\";
const SEPARATOR: &str = "?>";
const DEPTH: usize = 32;

#[derive(Debug, Default)]
pub(crate) struct Catalog {
    templates: HashMap<String, Template>,
    edges: BTreeMap<String, BTreeSet<String>>,
    composers: Vec<Composer>,
    directories: Vec<PathBuf>,
    flows: Vec<Flow>,
    renderers: BTreeMap<String, BTreeSet<String>>,
    listeners: BTreeMap<String, Listening>,
    data: Memo<ViewData>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Listening {
    Events(Vec<(String, String)>),
    Unknown,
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
        return self.data.get_or_compute(collect);
    }

    pub(crate) fn forget_data(&mut self) {
        self.data = Memo::new();
    }

    pub(crate) fn with_listeners(mut self, context: &Context<'_>, sources: &[Source]) -> Self {
        self.evaluate_listeners(context, sources);
        return self;
    }

    fn evaluate_listeners(&mut self, context: &Context<'_>, sources: &[Source]) {
        let hierarchy = Hierarchy(context.metadata);
        if !hierarchy.exists(LIVEWIRE_COMPONENT) {
            return;
        }
        let arena = LocalArena::new();
        let analyses = Analyses::new(
            context,
            &arena,
            sources.iter().map(|source| return &source.file),
        );
        let mut classes: Vec<String> = context
            .metadata
            .class_likes
            .values()
            .map(|class| return class.original_name.to_string())
            .filter(|class| return hierarchy.is(class, LIVEWIRE_COMPONENT))
            .filter(|class| {
                return context
                    .metadata
                    .get_declaring_method_class(class.as_bytes(), GET_LISTENERS.as_bytes())
                    .is_some_and(|declaring| {
                        return !declaring.to_string().starts_with(LIVEWIRE_NAMESPACE);
                    });
            })
            .collect();
        classes.sort();
        for class in classes {
            let listening = returned_entries(&analyses, &class, GET_LISTENERS).map_or(
                Listening::Unknown,
                |entries| {
                    return Listening::Events(
                        entries
                            .into_iter()
                            .flat_map(|(event, handlers)| {
                                return handlers.into_iter().map(move |handler| {
                                    return (
                                        event.clone().unwrap_or_else(|| return handler.clone()),
                                        handler,
                                    );
                                });
                            })
                            .collect(),
                    );
                },
            );
            self.listeners.insert(class.to_ascii_lowercase(), listening);
        }
    }

    pub(crate) fn listening(&self, class: &str) -> Option<&Listening> {
        return self.listeners.get(&class.to_ascii_lowercase());
    }

    pub(crate) fn aliases(&self, name: &str) -> Vec<String> {
        let mut aliases: BTreeSet<String> = self
            .templates
            .values()
            .filter(|template| return template.names.iter().any(|known| return known == name))
            .flat_map(|template| return template.names.iter().cloned())
            .collect();
        aliases.insert(name.to_owned());
        return aliases.into_iter().collect();
    }

    pub(crate) fn renderers(&self, name: &str) -> impl Iterator<Item = &String> {
        return self.renderers.get(name).into_iter().flatten();
    }

    pub(crate) fn member(&self, path: &str) -> Option<Member> {
        let template = self.templates.get(path)?;
        let name = template.primary_name()?;
        return Some(Member {
            path: path.to_owned(),
            first: 1,
            last: template.lines(),
            target: Target {
                kind: Kind::View,
                class: None,
                member: name.to_owned(),
            },
        });
    }

    pub(crate) fn class_lines(&self, path: &str) -> Option<u32> {
        return self.templates.get(path)?.class_lines();
    }

    pub(crate) fn lines(&self, path: &str) -> Option<u32> {
        return self.templates.get(path).map(Template::lines);
    }

    pub(crate) fn flows(&self) -> &[Flow] {
        return &self.flows;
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
        } else if project.is_directory(&child) {
            templates_under(project, &child, depth.saturating_add(1), found);
        }
    }
}

struct Built {
    path: PathBuf,
    compiled: Compiled,
    class: Option<(String, u32)>,
}

const PHP_OPEN: &str = "<?php";
const PHP_CLOSE: &str = "?>";

fn class_portion(template: &str) -> Option<(usize, usize)> {
    let open = template.find(PHP_OPEN)?;
    let close = template
        .get(open..)?
        .find(PHP_CLOSE)?
        .saturating_add(open)
        .saturating_add(PHP_CLOSE.len());
    return Some((open, close));
}

fn blanked(template: &str, start: usize, end: usize) -> String {
    return template
        .char_indices()
        .map(|(at, character)| {
            return if (start..end).contains(&at) && character != '\n' {
                ' '
            } else {
                character
            };
        })
        .collect();
}

type Compiling = Result<(Compiled, Option<(String, u32)>), String>;

fn compile_one(
    project: &Project,
    path: &Path,
    environment: &Environment,
    lookup: &dyn Lookup,
) -> Result<Compiling, IndexError> {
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
    let portion = environment
        .livewire
        .as_ref()
        .filter(|_| return is_single_file_component(&template))
        .and_then(|_| return class_portion(&template));
    let (source, class) = match portion {
        Some((start, end)) => (
            Cow::Owned(blanked(&template, start, end)),
            template
                .get(..end)
                .map(|class| return (blanked(class, 0, start), 0)),
        ),
        None => (Cow::Borrowed(template.as_str()), None),
    };
    return Ok(
        compile_template(&source, Some(&display), environment, lookup)
            .map(|compiled| return (compiled, class))
            .map_err(|error: CompileError| {
                return format!("the template does not compile: {error}");
            }),
    );
}

fn contents(compiled: &Compiled, class: Option<&str>) -> (Vec<u8>, Vec<Segment>) {
    let mut contents = class.map_or_else(Vec::new, |class| return class.as_bytes().to_vec());
    contents.extend_from_slice(PROLOGUE.as_bytes());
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
    anonymous: BTreeMap<PathBuf, String>,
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

    fn mount_anonymous(&self, path: &Path, line: u32, mounts: &mut Vec<Mount>) {
        if let Some(class) = self.anonymous.get(path) {
            mounts.push(Mount {
                line,
                mounted: Mounted::Class(class.clone()),
            });
        }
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
                Some(LivewireTarget::SingleFile(path)) => {
                    rendered.extend(self.path_names(&path).cloned());
                    self.mount_anonymous(&path, livewire.location.line, mounts);
                }
                Some(LivewireTarget::MultiFile(directory)) => {
                    if let Some((view, _)) = multi_file(&directory) {
                        rendered.extend(self.path_names(&view).cloned());
                    }
                    self.mount_anonymous(&directory, livewire.location.line, mounts);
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

const fn inclusion_flow(inclusion: Inclusion) -> Option<(bool, usize)> {
    return match inclusion {
        Inclusion::Include
        | Inclusion::IncludeIf
        | Inclusion::IncludeAlias
        | Inclusion::IncludeFirst
        | Inclusion::Extends
        | Inclusion::ExtendsFirst => Some((true, 1)),
        Inclusion::IncludeWhen | Inclusion::IncludeUnless => Some((true, 2)),
        Inclusion::IncludeIsolated | Inclusion::Component | Inclusion::ComponentFirst => {
            Some((false, 1))
        }
        Inclusion::ComponentAlias => None,
        Inclusion::Each => Some((false, 0)),
    };
}

fn flows(own: &[String], compiled: &Compiled) -> Vec<Flow> {
    let references = compiled.references();
    let mut found: Vec<Flow> = references
        .views
        .iter()
        .filter_map(|view| {
            let (inherits, position) = inclusion_flow(view.inclusion)?;
            let passed = if view.inclusion == Inclusion::Each {
                each(&view.expression)
            } else {
                passed(&view.expression, position)
            };
            return Some(Flow {
                from: own.to_vec(),
                to: view.names.clone(),
                inherits,
                passed,
            });
        })
        .collect();
    found.extend(references.components.iter().filter_map(|component| {
        let ComponentTarget::View(name) = &component.target else {
            return None;
        };
        let passed = component
            .attributes
            .iter()
            .map(|attribute| {
                let variable = match &attribute.value {
                    AttributeValue::Expression(expression) => expression
                        .trim()
                        .strip_prefix('$')
                        .filter(|name| {
                            return !name.is_empty()
                                && name.bytes().all(|byte| {
                                    return byte.is_ascii_alphanumeric() || byte == b'_';
                                });
                        })
                        .map_or(Passed::Unknown, |name| {
                            return Passed::Variable(name.to_owned());
                        }),
                    AttributeValue::Literal(_) | AttributeValue::Flag => Passed::Unknown,
                };
                return (camel(&attribute.name), variable);
            })
            .collect();
        return Some(Flow {
            from: own.to_vec(),
            to: vec![name.clone()],
            inherits: false,
            passed,
        });
    }));
    return found;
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
    let results: Vec<(PathBuf, Compiling)> = found
        .par_iter()
        .map(|path| {
            return compile_one(project, path, environment, lookup)
                .map(|result| return (path.clone(), result));
        })
        .collect::<Result<_, _>>()?;
    let mut compiled: Vec<Built> = Vec::with_capacity(results.len());
    for (path, result) in results {
        match result {
            Ok((template, class)) => compiled.push(Built {
                path,
                compiled: template,
                class,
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

fn multi_file(directory: &Path) -> Option<(PathBuf, PathBuf)> {
    let stem = strip_zaps(directory.file_name()?.to_str()?);
    return Some((
        directory.join(format!("{stem}{EXTENSION}")),
        directory.join(format!("{stem}.php")),
    ));
}

struct AnonymousClass(Option<Span>);

struct FirstAnonymous;

impl<'ast, 'arena> Walker<'ast, 'arena, AnonymousClass> for FirstAnonymous {
    fn walk_in_anonymous_class(
        &self,
        class: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        found: &mut AnonymousClass,
    ) {
        if found.0.is_none() {
            found.0 = Some(class.span());
        }
    }
}

fn anonymous_class(file: &File) -> Option<String> {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let mut found = AnonymousClass(None);
    FirstAnonymous.walk_program(program, &mut found);
    return found
        .0
        .map(|span| return get_anonymous_class_name(file, span).to_string());
}

struct Stored {
    path: PathBuf,
    compiled: Compiled,
    file: File,
    class: Option<ClassPortion>,
    segments: Vec<Segment>,
}

fn stored(root: &Path, compiled: Vec<Built>) -> Vec<Stored> {
    return compiled
        .into_iter()
        .map(
            |Built {
                 path,
                 compiled,
                 class,
             }| {
                let (bytes, segments) = contents(
                    &compiled,
                    class.as_ref().map(|(class, _)| return class.as_str()),
                );
                let file = File::ephemeral(
                    Cow::Owned(logical(root, &path).into_bytes()),
                    Cow::Owned(bytes),
                );
                let class = class.map(|(class, template_offset)| {
                    return ClassPortion {
                        length: class.len(),
                        template_offset,
                    };
                });
                return Stored {
                    path,
                    compiled,
                    file,
                    class,
                    segments,
                };
            },
        )
        .collect();
}

fn anonymous_owners(
    project: &Project,
    stored: &[Stored],
) -> Result<(BTreeMap<PathBuf, String>, Vec<File>), IndexError> {
    let mut owners = BTreeMap::new();
    let mut classes = Vec::new();
    for template in stored {
        if template.class.is_some()
            && let Some(class) = anonymous_class(&template.file)
        {
            owners.insert(template.path.clone(), class);
            continue;
        }
        let Some(directory) = template.path.parent() else {
            continue;
        };
        let Some((view, class_path)) = multi_file(directory) else {
            continue;
        };
        if view != template.path || !project.exists(&class_path) {
            continue;
        }
        let file = load(project, &class_path)?;
        if let Some(class) = anonymous_class(&file) {
            owners.insert(directory.to_path_buf(), class.clone());
            owners.insert(template.path.clone(), class);
            classes.push(file);
        }
    }
    return Ok((owners, classes));
}

fn catalogued(
    linking: &Linking<'_>,
    hooks: &ViewHooks,
    stored: Vec<Stored>,
) -> (Catalog, Vec<File>) {
    let mut catalog = Catalog {
        composers: hooks.composers().to_vec(),
        ..Catalog::default()
    };
    for (class, views) in linking.class_views.values() {
        for view in views {
            catalog
                .renderers
                .entry(view.clone())
                .or_default()
                .insert(class.clone());
        }
    }
    let mut files = Vec::with_capacity(stored.len());
    for Stored {
        path,
        compiled,
        file,
        class,
        segments,
    } in stored
    {
        let mut mounts = Vec::new();
        let mut rendered = linking.rendered(&compiled, &mut mounts);
        for island in compiled.islands() {
            rendered.extend(linking.rendered(&island.compiled, &mut mounts));
        }
        let own: Vec<String> = linking.path_names(&path).cloned().collect();
        catalog.flows.extend(flows(&own, &compiled));
        for island in compiled.islands() {
            catalog.flows.extend(flows(&own, &island.compiled));
        }
        for name in &own {
            catalog
                .edges
                .entry(name.clone())
                .or_default()
                .extend(rendered.iter().cloned());
        }
        let mut owners: Vec<String> = linking
            .class_views
            .values()
            .filter(|(_, views)| return own.iter().any(|name| return views.contains(name)))
            .map(|(class, _)| return class.clone())
            .collect();
        owners.extend(linking.anonymous.get(&path).cloned());
        catalog.templates.insert(
            String::from_utf8_lossy(file.name.as_ref()).into_owned(),
            Template {
                class_portion: class,
                segments,
                names: own,
                owners,
                mounts,
            },
        );
        files.push(file);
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
        unevaluated,
    } = wire(&Inputs {
        project,
        application,
        hooks,
        paths,
        providers,
    })?;
    let mut untyped: Vec<Untyped> = unevaluated;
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
    let stored = stored(project.root(), compiled);
    let (anonymous, classes) = anonymous_owners(project, &stored)?;
    let linking = Linking {
        environment: &environment,
        lookup: &lookup,
        names,
        class_views,
        anonymous,
    };
    let (mut catalog, mut files) = catalogued(&linking, hooks, stored);
    files.extend(classes);
    catalog.directories = directories;
    return Ok(Compilation {
        files,
        catalog,
        untyped,
    });
}
