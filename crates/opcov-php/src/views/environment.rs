use std::borrow::Cow;
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::Mutex;

use mago_allocator::LocalArena;
use mago_analyzer::settings::Settings as Analysis;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::scanner::scan_program;
use mago_database::file::File;
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;

use super::registrations::{BladeCall, LivewireCall, ViewHooks};
use crate::blade::{
    ClassShape, Components, Entry, Environment, Livewire, LivewireFinder, Lookup, Markers,
    ShortOpenTag, SmartKeys, Views,
};
use crate::consumers::Untyped;
use crate::index::IndexError;
use crate::project::{Application, Project, Registration, ViewPath};

const CONSTRUCTOR: &str = "__construct";
const VIEW_CONFIG: &str = "view";
const LIVEWIRE_CONFIG: &str = "livewire";
const PATHS: &str = "paths";
const COMPILED: &str = "compiled";
const COMPONENT_LOCATIONS: &str = "component_locations";
const COMPONENT_NAMESPACES: &str = "component_namespaces";
const CLASS_NAMESPACE: &str = "class_namespace";
const VIEW_PATH: &str = "view_path";
const DEFAULT_CLASS_NAMESPACE: &str = "App\\Livewire";
const LIVEWIRE_PROVIDER: &str = "Livewire\\LivewireServiceProvider";
const APPLICATION: &str = "Illuminate\\Foundation\\Application";
const VENDOR_VIEWS: &str = "vendor";
const LIVEWIRE_CACHE: &str = "livewire";
const DEPTH: usize = 16;

pub(super) struct Shapes<'a> {
    project: &'a Project,
    analysis: &'a Analysis,
    metadata: &'a [&'a CodebaseMetadata],
    scanned: Mutex<HashMap<String, Option<ClassShape>>>,
}

impl<'a> Shapes<'a> {
    pub(super) fn new(
        project: &'a Project,
        analysis: &'a Analysis,
        metadata: &'a [&'a CodebaseMetadata],
    ) -> Self {
        return Self {
            project,
            analysis,
            metadata,
            scanned: Mutex::new(HashMap::new()),
        };
    }

    fn declared(
        metadata: &CodebaseMetadata,
        class: &str,
    ) -> Option<(Option<String>, Option<Vec<String>>)> {
        let declared = metadata.get_class_like(class.as_bytes())?;
        let parameters = metadata
            .get_method(class.as_bytes(), CONSTRUCTOR.as_bytes())
            .map(|constructor| {
                return constructor
                    .parameters
                    .iter()
                    .map(|parameter| {
                        return String::from_utf8_lossy(parameter.get_name().0.as_bytes())
                            .trim_start_matches('$')
                            .to_owned();
                    })
                    .collect();
            });
        let parent = declared
            .direct_parent_class
            .map(|parent| return parent.to_string());
        return Some((parent, parameters));
    }

    fn scan(&self, class: &str) -> Option<(Option<String>, Option<Vec<String>>)> {
        let path = self.project.class_file(class)?;
        let contents = self.project.read(&path).ok()?;
        let file = File::ephemeral(
            Cow::Owned(path.to_string_lossy().into_owned().into_bytes()),
            Cow::Owned(contents),
        );
        let arena = LocalArena::new();
        let program = parse_file(&arena, &file);
        let names = NameResolver::new(&arena).resolve(program);
        let metadata = scan_program(&arena, &file, program, &names, self.analysis.version);
        return Self::declared(&metadata, class);
    }

    fn shape(&self, class: &str, depth: usize) -> Option<ClassShape> {
        let key = class.trim_start_matches('\\').to_ascii_lowercase();
        if let Some(known) = self
            .scanned
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .get(&key)
        {
            return known.clone();
        }
        let declared = self
            .metadata
            .iter()
            .find_map(|metadata| return Self::declared(metadata, &key))
            .or_else(|| return self.scan(&key));
        let shape = declared.map(|(parent, parameters)| {
            let parameters = parameters.unwrap_or_else(|| {
                return parent
                    .filter(|_| return depth < DEPTH)
                    .and_then(|parent| return self.shape(&parent, depth.saturating_add(1)))
                    .map_or_else(Vec::new, |shape| return shape.parameters);
            });
            return ClassShape { parameters };
        });
        self.scanned
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .insert(key, shape.clone());
        return shape;
    }
}

impl Lookup for Shapes<'_> {
    fn class(&self, name: &str) -> Option<ClassShape> {
        return self.shape(name, 0);
    }

    fn entry(&self, path: &Path) -> Option<Entry> {
        if self.project.exists(path) {
            return Some(Entry::File);
        }
        return self.project.is_directory(path).then_some(Entry::Directory);
    }

    fn contents(&self, path: &Path) -> Option<String> {
        return self
            .project
            .read(path)
            .ok()
            .and_then(|bytes| return String::from_utf8(bytes).ok());
    }
}

pub(super) struct Wired {
    pub(super) environment: Environment,
    pub(super) livewire_views: Option<PathBuf>,
    pub(super) unevaluated: Vec<Untyped>,
}

pub(super) struct Inputs<'a> {
    pub(super) project: &'a Project,
    pub(super) application: &'a Application,
    pub(super) hooks: &'a ViewHooks,
    pub(super) paths: &'a [ViewPath],
    pub(super) providers: &'a [String],
}

fn read_error(path: PathBuf) -> impl FnOnce(std::io::Error) -> IndexError {
    return move |error| return IndexError::Read { path, error };
}

struct Settings<'a> {
    inputs: &'a Inputs<'a>,
    unevaluated: Vec<Untyped>,
}

type Entries = Vec<(Option<String>, Vec<PathBuf>)>;

impl Settings<'_> {
    fn package_default(&self, class: &str, levels: usize, name: &str) -> Option<PathBuf> {
        let mut directory = self.inputs.project.class_file(class)?;
        for _ in 0..levels {
            directory = directory.parent()?.to_path_buf();
        }
        return Some(directory.join("config").join(format!("{name}.php")));
    }

    fn read(
        &mut self,
        name: &str,
        key: &str,
        default: Option<PathBuf>,
    ) -> Result<Option<Entries>, IndexError> {
        let Inputs {
            project,
            application,
            ..
        } = self.inputs;
        let configured = Project::config_file(application, name);
        let files = std::iter::once(configured).chain(default);
        for file in files {
            let Some(setting) = project
                .setting(application, &file, key)
                .map_err(read_error(file.clone()))?
            else {
                continue;
            };
            let mut entries = Vec::with_capacity(setting.len());
            for (entry_key, values) in setting {
                match values {
                    Some(values) => entries.push((
                        entry_key,
                        values.iter().map(PathBuf::from).collect(),
                    )),
                    None => self.unevaluated.push(Untyped {
                        path: format!("config/{name}.php"),
                        error: format!(
                            "`{key}` holds a value opcov cannot evaluate, so the templates it names are not searched"
                        ),
                    }),
                }
            }
            return Ok(Some(entries));
        }
        return Ok(None);
    }

    fn paths(
        &mut self,
        name: &str,
        key: &str,
        default: Option<PathBuf>,
    ) -> Result<Option<Vec<PathBuf>>, IndexError> {
        return Ok(self.read(name, key, default)?.map(|entries| {
            return entries
                .into_iter()
                .flat_map(|(_, paths)| return paths)
                .collect();
        }));
    }

    fn single(
        &mut self,
        name: &str,
        key: &str,
        default: Option<PathBuf>,
    ) -> Result<Option<String>, IndexError> {
        return Ok(self
            .paths(name, key, default)?
            .and_then(|paths| return paths.into_iter().next())
            .map(|path| return path.to_string_lossy().into_owned()));
    }
}

fn components(inputs: &Inputs<'_>, views: &mut Views) -> Components {
    let namespace = inputs
        .project
        .app_namespace(inputs.application)
        .unwrap_or_default();
    let mut components = Components::new(&namespace);
    for call in inputs.hooks.blade() {
        match call {
            BladeCall::Component {
                class,
                alias,
                prefix,
            } => components.component(class, alias.as_deref(), prefix),
            BladeCall::ComponentNamespace { namespace, prefix } => {
                components.component_namespace(namespace, prefix);
            }
            BladeCall::AnonymousNamespace { directory, prefix } => {
                components.anonymous_component_namespace(directory, prefix.as_deref());
            }
            BladeCall::Directive { .. }
            | BladeCall::Condition(_)
            | BladeCall::AliasComponent { .. }
            | BladeCall::AliasInclude { .. }
            | BladeCall::Stringable
            | BladeCall::DoubleEncoding(_) => {}
        }
    }
    for path in inputs.paths {
        if path.registration == Registration::AnonymousComponents {
            components.anonymous_component_path(views, &path.directory, path.namespace.as_deref());
        }
    }
    return components;
}

fn livewire(
    inputs: &Inputs<'_>,
    settings: &mut Settings<'_>,
    views: &mut Views,
    components: &mut Components,
    compiled: &Path,
) -> Result<Option<(Livewire, PathBuf)>, IndexError> {
    if !inputs
        .providers
        .iter()
        .any(|provider| return provider.eq_ignore_ascii_case(LIVEWIRE_PROVIDER))
    {
        return Ok(None);
    }
    let application = inputs.application;
    let default = settings.package_default(LIVEWIRE_PROVIDER, 2, LIVEWIRE_CONFIG);
    let class_namespace = settings
        .single(LIVEWIRE_CONFIG, CLASS_NAMESPACE, default.clone())?
        .unwrap_or_else(|| return DEFAULT_CLASS_NAMESPACE.to_owned());
    let mut finder = LivewireFinder::new(&class_namespace);
    let locations = settings
        .paths(LIVEWIRE_CONFIG, COMPONENT_LOCATIONS, default.clone())?
        .unwrap_or_else(|| {
            return vec![
                application.resources().join("views/components"),
                application.resources().join("views/livewire"),
            ];
        });
    for location in locations {
        finder.add_location(Some(location.clone()), None);
        if inputs.project.is_directory(&location) {
            components.anonymous_component_path(views, &location, None);
            views.add_location(location);
        }
    }
    for (namespace, locations) in settings
        .read(LIVEWIRE_CONFIG, COMPONENT_NAMESPACES, default.clone())?
        .unwrap_or_default()
    {
        let Some(namespace) = namespace else {
            continue;
        };
        for location in locations {
            finder.add_namespace(&namespace, Some(location.clone()), None);
            if inputs.project.is_directory(&location) {
                components.anonymous_component_path(views, &location, Some(&namespace));
                views.add_namespace(&namespace, location);
            }
        }
    }
    for path in inputs.paths {
        if path.registration != Registration::Livewire {
            continue;
        }
        match &path.namespace {
            Some(namespace) => finder.add_namespace(namespace, Some(path.directory.clone()), None),
            None => finder.add_location(Some(path.directory.clone()), None),
        }
    }
    for call in inputs.hooks.livewire() {
        match call {
            LivewireCall::Component { name, class } => {
                finder.add_class_component(name.as_deref(), class);
            }
            LivewireCall::Location {
                namespace: Some(namespace),
                class_namespace,
            } => finder.add_namespace(namespace, None, Some(class_namespace)),
            LivewireCall::Location {
                namespace: None,
                class_namespace,
            } => finder.add_location(None, Some(class_namespace)),
        }
    }
    let view_path = settings
        .single(LIVEWIRE_CONFIG, VIEW_PATH, default)?
        .map_or_else(
            || return application.resources().join("views/livewire"),
            PathBuf::from,
        );
    return Ok(Some((
        Livewire {
            finder,
            markers: Markers::Injected,
            keys: SmartKeys::Enabled,
            cache: compiled.join(LIVEWIRE_CACHE),
        },
        view_path,
    )));
}

pub(super) fn wire(inputs: &Inputs<'_>) -> Result<Wired, IndexError> {
    let application = inputs.application;
    let mut settings = Settings {
        inputs,
        unevaluated: Vec::new(),
    };
    let framework = settings.package_default(APPLICATION, 4, VIEW_CONFIG);
    let paths = settings
        .paths(VIEW_CONFIG, PATHS, framework.clone())?
        .unwrap_or_else(|| return vec![application.resources().join("views")]);
    let compiled = settings
        .single(VIEW_CONFIG, COMPILED, framework)?
        .map_or_else(
            || return application.storage().join("framework/views"),
            PathBuf::from,
        );
    let mut views = Views::new(paths.clone());
    for path in inputs.paths {
        match (path.registration, &path.namespace) {
            (Registration::Views, Some(namespace)) => {
                for base in &paths {
                    let published = base.join(VENDOR_VIEWS).join(namespace);
                    if inputs.project.is_directory(&published) {
                        views.add_namespace(namespace, published);
                    }
                }
                views.add_namespace(namespace, path.directory.clone());
            }
            (Registration::Namespace, Some(namespace)) => {
                views.add_namespace(namespace, path.directory.clone());
            }
            (Registration::Location, _) => views.add_location(path.directory.clone()),
            (
                Registration::Views
                | Registration::Namespace
                | Registration::AnonymousComponents
                | Registration::Livewire,
                _,
            ) => {}
        }
    }
    let mut components = components(inputs, &mut views);
    let livewire = livewire(
        inputs,
        &mut settings,
        &mut views,
        &mut components,
        &compiled,
    )?;
    let (directives, _) = inputs.hooks.directives();
    let (livewire, livewire_views) = livewire.map_or((None, None), |(livewire, views)| {
        return (Some(livewire), Some(views));
    });
    return Ok(Wired {
        environment: Environment {
            base_path: application.base().to_string_lossy().into_owned(),
            views,
            components,
            directives,
            echo: inputs.hooks.echo(),
            stringables: inputs.hooks.stringables(),
            short_open_tag: ShortOpenTag::Disabled,
            livewire,
        },
        livewire_views,
        unevaluated: settings.unevaluated,
    });
}
