use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::path::{Path, PathBuf};

use mago_allocator::LocalArena;
use mago_analyzer::plugin::PluginRegistry;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::{CodebaseEntryKeys, CodebaseMetadata};
use mago_codex::populator::populate_codebase;
use mago_codex::reference::SymbolReferences;
use mago_codex::signature_builder::build_file_signature;
use mago_database::file::{File, HasFileId};
use mago_names::resolver::NameResolver;
use mago_prelude::Prelude;
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use mago_word::Word;
use std::sync::{Arc, Mutex, OnceLock};

use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use crate::analysis::Context;
use crate::cache::{
    CacheError, Digest, Key, Remembered, ScanCache, Stamp, decode_compressed, digest,
    encode_compressed,
};
use crate::closure_parameters::ClosureParameters;
use crate::consumers::Untyped;
use crate::declared::scan_declared;
use crate::facts::FileFacts;
use crate::hierarchy::{TraitUsers, trait_users};
use crate::inferred::{self, Inferred, Returned};
use crate::kept::KeptElements;
use crate::laravel;
use crate::laravel::routing::{self, Loaded};
use crate::laravel::{
    AuthUsers, ConfigurationBase, ExplicitModelClosures, Hooks, ListenerSources, Listeners,
    ModelClosures, RegisteredProviders, RegistrationInputs, Registrations,
};
use crate::narrowing::{Exact, Held, Supplied, Unshared};
use crate::parallel::Memo;
use crate::project::{
    Application, BOOTSTRAP, CallSite, Called, Inclusion, Loading, Loads, Project, Provided,
    Registration, Resolved, ViewPath, calls, loads,
};
use crate::references::{Reach, referenced_classes};
use crate::routes::{RouteTable, RoutesError};
use crate::sites::{Dynamism, dynamism};
use crate::stubs;
use crate::trait_scope::TraitScope;
use crate::views::{self, Catalog, ViewHooks};

const PRELUDE: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/prelude.bin"));

#[derive(Debug)]
pub enum IndexError {
    Prelude(String),
    Read {
        path: PathBuf,
        error: std::io::Error,
    },
    Cache {
        name: String,
        error: CacheError,
    },
    Returns(CacheError),
    Routes {
        path: PathBuf,
        error: Box<RoutesError>,
    },
}

impl std::fmt::Display for IndexError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        return match self {
            Self::Read { path, error } => {
                write!(formatter, "cannot read {}: {error}", path.display())
            }
            Self::Prelude(error) => write!(
                formatter,
                "cannot load the PHP prelude built into opcov: {error}"
            ),
            Self::Cache { name, error } => {
                write!(formatter, "cannot cache the scan of {name}: {error}")
            }
            Self::Returns(error) => {
                write!(formatter, "cannot cache the inferred return types: {error}")
            }
            Self::Routes { path, error } => {
                write!(
                    formatter,
                    "cannot read the routes {}: {error}",
                    path.display()
                )
            }
        };
    }
}

impl std::error::Error for IndexError {}

impl IndexError {
    fn path(&self) -> Option<&Path> {
        return match self {
            Self::Read { path, .. } | Self::Routes { path, .. } => Some(path),
            Self::Prelude(_) | Self::Cache { .. } | Self::Returns(_) => None,
        };
    }
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct IndexStats {
    pub scanned: usize,
    pub sources: usize,
    pub models: usize,
    pub facades: usize,
}

pub struct Index {
    pub(crate) metadata: CodebaseMetadata,
    pub(crate) registry: PluginRegistry,
    pub(crate) settings: Settings,
    pub(crate) sources: Vec<Source>,
    pub(crate) forwards: laravel::Forwards,
    pub(crate) hooks: Hooks,
    pub(crate) listeners: Listeners,
    pub(crate) bootstrap: Option<File>,
    pub(crate) registered: RegisteredProviders,
    pub(crate) followed: Followed,
    pub(crate) symbol_references: SymbolReferences,
    pub(crate) trait_users: TraitUsers,
    pub(crate) inferred: Inferred,
    pub(crate) positions: HashMap<String, usize>,
    pub(crate) untyped: Vec<Untyped>,
    pub(crate) views: Catalog,
    pub(crate) implied: Memo<HashMap<String, FileFacts>>,
    pub(crate) registrations: Registrations,
    pub(crate) packages: laravel::Packages,
    pub(crate) routes: RouteTable,
    pub(crate) codebase: Codebase,
    pub(crate) fresh: Unshared,
    pub(crate) exact: Arc<Exact>,
    pub(crate) supplied: Supplied,
    pub(crate) held: OnceLock<Held>,
    root: PathBuf,
    stats: IndexStats,
}

pub(crate) type Signature = Vec<(Word, u64, Vec<(Word, u64)>)>;

pub(crate) fn signature(metadata: &CodebaseMetadata) -> Signature {
    let mut nodes: Signature = metadata
        .file_signatures
        .values()
        .flat_map(|file| return file.ast_nodes.iter())
        .map(|node| {
            return (
                node.name,
                node.signature_hash,
                node.children
                    .iter()
                    .map(|child| return (child.name, child.signature_hash))
                    .collect(),
            );
        })
        .collect();
    nodes.sort();
    return nodes;
}

pub(crate) struct Record {
    pub(crate) keys: CodebaseEntryKeys,
    pub(crate) signature: Signature,
    pub(crate) references: BTreeSet<String>,
    pub(crate) hooks: Hooks,
    pub(crate) dynamic: Dynamism,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Followed {
    pub(crate) unresolved: Vec<Untyped>,
    pub(crate) views: Vec<ViewPath>,
    pub(crate) loaded: Vec<Loaded>,
}

pub(crate) struct Source {
    pub(crate) file: File,
    pub(crate) path: String,
    pub(crate) facts: Arc<Memo<FileFacts>>,
    pub(crate) record: Record,
}

impl Source {
    pub(crate) fn new(file: File, record: Record) -> Self {
        let path = String::from_utf8_lossy(file.name.as_ref()).into_owned();
        return Self {
            file,
            path,
            facts: Arc::new(Memo::new()),
            record,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Deferral {
    Provider,
    Abstract,
}

#[derive(Clone)]
struct Pending {
    includer: PathBuf,
    inclusion: Inclusion,
    late: Option<String>,
}

impl std::fmt::Debug for Index {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        return formatter
            .debug_struct("Index")
            .field("root", &self.root)
            .field("stats", &self.stats)
            .finish_non_exhaustive();
    }
}

fn logical_name(root: &Path, path: &Path) -> String {
    return path
        .strip_prefix(root)
        .unwrap_or(path)
        .to_string_lossy()
        .into_owned();
}

fn loaded_file(
    project: &Project,
    path: &Path,
    content: std::io::Result<Vec<u8>>,
) -> Result<File, IndexError> {
    let content = content.map_err(|error| {
        return IndexError::Read {
            path: path.to_path_buf(),
            error,
        };
    })?;
    return Ok(File::ephemeral(
        Cow::Owned(logical_name(project.root(), path).into_bytes()),
        Cow::Owned(content),
    ));
}

pub(crate) fn load(project: &Project, path: &Path) -> Result<File, IndexError> {
    return loaded_file(project, path, project.read(path));
}

#[derive(serde::Serialize, serde::Deserialize)]
pub(crate) struct Scanned {
    pub(crate) metadata: CodebaseMetadata,
    pub(crate) references: BTreeSet<String>,
    pub(crate) hooks: Hooks,
    pub(crate) dynamic: Dynamism,
    pub(crate) loads: Loads,
}

fn locked<T>(mutex: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    return mutex
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner);
}

fn claim<T: Eq + std::hash::Hash>(seen: &Mutex<HashSet<T>>, item: T) -> bool {
    return seen
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner)
        .insert(item);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ReturnTypes {
    Inferred,
    Recalled,
}

struct Scan {
    parts: Vec<Part>,
    bootstrap: Option<File>,
    registered: RegisteredProviders,
    followed: Followed,
    views: Catalog,
}

pub(crate) struct Remembrance {
    remembered: Remembered,
    return_types: ReturnTypes,
}

#[derive(Debug)]
pub struct Build {
    pub index: Index,
    pub cache: ScanCache,
    pub parsed: usize,
    pub returns: ReturnTypes,
    pub changed: bool,
}

struct Caching {
    previous: Mutex<BTreeMap<Key, Vec<u8>>>,
    vendor: bool,
}

impl Caching {
    fn new(previous: ScanCache, lock: Option<Digest>) -> Self {
        let vendor_valid = lock.is_some() && previous.vendor == lock;
        let entries = previous
            .entries
            .into_iter()
            .filter(|(key, _)| return vendor_valid || key.stamp != Stamp::Vendor)
            .collect();
        return Self {
            previous: Mutex::new(entries),
            vendor: lock.is_some(),
        };
    }

    fn reuse(&self, key: &Key) -> Option<Obtained> {
        let bytes = self
            .previous
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .remove(key)?;
        let scanned = decode_compressed(&bytes)?;
        return Some(Obtained {
            scanned,
            fresh: Fresh::Reused,
            entry: Some((key.clone(), bytes)),
        });
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Fresh {
    Parsed,
    Reused,
}

struct Obtained {
    scanned: Scanned,
    fresh: Fresh,
    entry: Option<(Key, Vec<u8>)>,
}

impl Obtained {
    fn encoded(key: Key, scanned: Scanned) -> Result<Self, IndexError> {
        let bytes = encode_compressed(&scanned).map_err(|error| {
            return IndexError::Cache {
                name: key.name.clone(),
                error,
            };
        })?;
        return Ok(Self {
            scanned,
            fresh: Fresh::Parsed,
            entry: Some((key, bytes)),
        });
    }
}

enum Visit {
    Source(File),
    Loaded(File),
    Path(PathBuf),
    Executed(PathBuf),
}

fn file_name(file: &File) -> String {
    return String::from_utf8_lossy(file.name.as_ref()).into_owned();
}

struct Walk<'a> {
    project: &'a Project,
    root: &'a Path,
    settings: &'a Settings,
    caching: Option<&'a Caching>,
    seen: &'a Mutex<HashSet<PathBuf>>,
    looked_up: &'a Mutex<HashSet<String>>,
    scanned: &'a Mutex<Vec<Part>>,
    failures: &'a Mutex<Vec<IndexError>>,
    application: Option<&'a Application>,
    followed: &'a Mutex<Followed>,
    pending: &'a Mutex<Vec<Pending>>,
    deferred: &'a Mutex<Vec<(PathBuf, Inclusion, Deferral)>>,
}

impl Walk<'_> {
    fn obtain_file(&self, file: &File, reach: Reach) -> Result<Obtained, IndexError> {
        let Some(caching) = self.caching else {
            return Ok(Obtained {
                scanned: scan(file, self.settings, reach),
                fresh: Fresh::Parsed,
                entry: None,
            });
        };
        let key = Key {
            name: file_name(file),
            reach,
            stamp: Stamp::Content(digest(file.contents.as_ref())),
        };
        if let Some(obtained) = caching.reuse(&key) {
            return Ok(obtained);
        }
        return Obtained::encoded(key, scan(file, self.settings, reach));
    }

    fn obtain_path(&self, path: &Path, reach: Reach) -> Result<Obtained, IndexError> {
        if let Some(caching) = self.caching
            && caching.vendor
            && self.project.is_vendored(path)
        {
            let key = Key {
                name: logical_name(self.root, path),
                reach,
                stamp: Stamp::Vendor,
            };
            let locked = self.project.locked(path);
            if let Some(obtained) = caching.reuse(&key) {
                return Ok(obtained);
            }
            let file = loaded_file(self.project, path, locked.read())?;
            return Obtained::encoded(key, scan(&file, self.settings, reach));
        }
        return self.obtain_file(&load(self.project, path)?, reach);
    }

    fn fail(&self, error: IndexError) {
        self.failures
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .push(error);
    }

    fn report(&self, includer: &Path, line: u32) {
        let report = unresolved(&logical_name(self.root, includer), line);
        locked(self.followed).unresolved.push(report);
    }

    fn include<'scope>(
        &'scope self,
        scope: &rayon::Scope<'scope>,
        application: &Application,
        includer: &Path,
        inclusions: Vec<Inclusion>,
        late: Option<&str>,
    ) {
        for inclusion in inclusions {
            if late.is_none() {
                let provider = inclusion
                    .enclosing_class()
                    .is_some_and(|class| return self.project.is_provider(application, class));
                if provider || inclusion.in_abstract_class() {
                    let deferral = if provider {
                        Deferral::Provider
                    } else {
                        Deferral::Abstract
                    };
                    locked(self.deferred).push((includer.to_path_buf(), inclusion, deferral));
                    continue;
                }
            }
            if inclusion.takes_arguments() {
                locked(self.pending).push(Pending {
                    includer: includer.to_path_buf(),
                    inclusion,
                    late: late.map(str::to_owned),
                });
                continue;
            }
            if inclusion.views() {
                match self
                    .project
                    .resolve_views(application, includer, &inclusion, late)
                {
                    Some(views) => locked(self.followed).views.extend(views),
                    None if inclusion.loading == Loading::Certain => {
                        self.report(includer, inclusion.line);
                    }
                    None => {}
                }
                continue;
            }
            match self
                .project
                .resolve(application, includer, &inclusion, late)
            {
                Resolved::Files(files) => {
                    self.loaded(includer, inclusion.line, &files);
                    for file in self.claimed(files) {
                        scope.spawn(move |scope| self.visit_script(scope, &file));
                    }
                }
                Resolved::Unknown if inclusion.loading == Loading::Certain => {
                    self.report(includer, inclusion.line);
                }
                Resolved::Unknown => {}
            }
        }
    }

    fn claimed(&self, files: Vec<PathBuf>) -> Vec<PathBuf> {
        return files
            .into_iter()
            .filter(|file| return self.project.holds_script(file) && claim(self.seen, file.clone()))
            .collect();
    }

    fn call_sites(
        &self,
        methods: &BTreeSet<String>,
    ) -> (Vec<(PathBuf, CallSite)>, BTreeMap<String, usize>) {
        let mentions = crate::consumers::Mentions::new(methods).ok();
        let (declarers, files) = {
            let parts = locked(self.scanned);
            let declarers = parts
                .iter()
                .flat_map(|part| return part.metadata.class_likes.values())
                .flat_map(|class| return class.methods.iter())
                .map(|method| return method.to_string().to_ascii_lowercase())
                .filter(|method| return methods.contains(method))
                .fold(
                    BTreeMap::new(),
                    |mut declarers: BTreeMap<String, usize>, method| {
                        let count = declarers.entry(method).or_default();
                        *count = count.saturating_add(1);
                        return declarers;
                    },
                );
            let files: Vec<File> = parts
                .iter()
                .filter_map(|part| {
                    return match &part.origin {
                        Origin::Source(file, ..) => Some(file),
                        Origin::Declarations => None,
                    };
                })
                .filter(|file| {
                    return mentions
                        .as_ref()
                        .is_none_or(|mentions| return mentions.in_source(file.contents.as_ref()));
                })
                .map(|file| {
                    return File::ephemeral(
                        Cow::Owned(file.name.to_vec()),
                        Cow::Owned(file.contents.to_vec()),
                    );
                })
                .collect();
            drop(parts);
            (declarers, files)
        };
        let sites = files
            .par_iter()
            .flat_map_iter(|file| {
                let arena = LocalArena::new();
                let program = parse_file(&arena, file);
                let names = NameResolver::new(&arena).resolve(program);
                let path = self.root.join(file_name(file));
                return calls(file, program, &names, methods)
                    .into_iter()
                    .map(move |site| return (path.clone(), site));
            })
            .collect();
        return (sites, declarers);
    }

    fn resolve_pending(&self, application: &Application) -> Vec<(Pending, Called)> {
        let pending = locked(self.pending).clone();
        let methods: BTreeSet<String> = pending
            .iter()
            .filter_map(|pending| return pending.inclusion.method())
            .map(str::to_ascii_lowercase)
            .collect();
        if methods.is_empty() {
            return pending
                .into_iter()
                .map(|pending| return (pending, Called::default()))
                .collect();
        }
        let (sites, declarers) = self.call_sites(&methods);
        return pending
            .into_iter()
            .map(|pending| {
                let unique = pending.inclusion.method().is_some_and(|method| {
                    return declarers
                        .get(&method.to_ascii_lowercase())
                        .is_none_or(|count| return *count <= 1);
                });
                let called = self.project.resolve_called(
                    application,
                    &pending.includer,
                    &pending.inclusion,
                    &sites,
                    pending.late.as_deref(),
                    unique,
                );
                return (pending, called);
            })
            .collect();
    }

    fn follow_calls(&self, application: &Application, provided: &[Provided]) {
        loop {
            let fresh = self.settle(application);
            if fresh.is_empty() {
                break;
            }
            rayon::scope(|scope| {
                for path in &fresh {
                    scope.spawn(|scope| self.visit_script(scope, path));
                }
            });
        }
        self.report_pending(application, provided);
    }

    fn settle(&self, application: &Application) -> Vec<PathBuf> {
        return self
            .resolve_pending(application)
            .into_iter()
            .flat_map(|(pending, called)| {
                self.loaded(&pending.includer, pending.inclusion.line, &called.files);
                return self.claimed(called.files);
            })
            .collect();
    }

    fn loaded(&self, includer: &Path, line: u32, files: &[PathBuf]) {
        if files.is_empty() {
            return;
        }
        locked(self.followed).loaded.push(Loaded {
            includer: includer.to_path_buf(),
            line,
            files: files.to_vec(),
        });
    }

    fn report_pending(&self, application: &Application, provided: &[Provided]) {
        for (pending, called) in self.resolve_pending(application) {
            if !called.matched && pending.inclusion.loading == Loading::Certain {
                self.report(&pending.includer, pending.inclusion.line);
            }
            for (caller, line) in called.unresolved {
                self.report(&caller, line);
            }
        }
        let deferred = locked(self.deferred).clone();
        for (includer, inclusion, deferral) in deferred {
            let covered = provided
                .iter()
                .any(|provided| return provided.file == includer);
            if !covered && deferral == Deferral::Abstract && inclusion.loading == Loading::Certain {
                self.report(&includer, inclusion.line);
            }
        }
    }

    fn templates(&self, registered: &RegisteredProviders) -> Catalog {
        let Some(application) = self.application else {
            return Catalog::default();
        };
        let parts = std::mem::take(&mut *locked(self.scanned));
        let paths = locked(self.followed).views.clone();
        let compiled = templates(
            self.project,
            self.settings,
            application,
            registered,
            &parts,
            &paths,
        );
        locked(self.scanned).extend(parts);
        return match compiled {
            Ok(compilation) => {
                rayon::scope(|scope| {
                    for file in compilation.files {
                        scope.spawn(|scope| self.visit(scope, Visit::Source(file)));
                    }
                });
                locked(self.followed).unresolved.extend(compilation.untyped);
                compilation.catalog
            }
            Err(error) => {
                self.fail(error);
                Catalog::default()
            }
        };
    }

    fn visit_script<'scope>(&'scope self, scope: &rayon::Scope<'scope>, path: &Path) {
        match load(self.project, path) {
            Ok(file) => self.visit(scope, Visit::Source(file)),
            Err(error) => self.fail(error),
        }
    }

    fn visit<'scope>(&'scope self, scope: &rayon::Scope<'scope>, visit: Visit) {
        let obtained = match &visit {
            Visit::Source(file) => self.obtain_file(file, Reach::Everything),
            Visit::Loaded(file) => self.obtain_file(file, Reach::Declarations),
            Visit::Path(path) => self.obtain_path(path, Reach::Declarations),
            Visit::Executed(path) => self.obtain_path(path, Reach::Everything),
        };
        let Obtained {
            scanned:
                Scanned {
                    metadata,
                    references,
                    hooks,
                    dynamic,
                    loads,
                },
            fresh,
            entry,
        } = match obtained {
            Ok(obtained) => obtained,
            Err(error) => return self.fail(error),
        };
        if let (Visit::Source(file), Some(application)) = (&visit, self.application) {
            let includer = self.root.join(file_name(file));
            self.include(scope, application, &includer, loads.inclusions, None);
        }
        let unseen: Vec<String> = references
            .iter()
            .filter(|class| return claim(self.looked_up, class.to_ascii_lowercase()))
            .cloned()
            .collect();
        let (name, origin) = match visit {
            Visit::Source(file) => (
                file.name.to_vec(),
                Origin::Source(file, references, dynamic),
            ),
            Visit::Loaded(file) => (file.name.to_vec(), Origin::Declarations),
            Visit::Path(path) | Visit::Executed(path) => (
                logical_name(self.root, &path).into_bytes(),
                Origin::Declarations,
            ),
        };
        self.scanned
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .push(Part {
                name,
                metadata,
                hooks,
                origin,
                fresh,
                entry,
            });
        for class in unseen {
            match laravel::real_time_facade(self.project, &class) {
                Ok(Some(stub)) => {
                    scope.spawn(move |scope| self.visit(scope, Visit::Loaded(stub)));
                    continue;
                }
                Ok(None) => {}
                Err(error) => {
                    self.fail(error);
                    continue;
                }
            }
            if let Some(path) = self.project.class_file(&class)
                && claim(self.seen, path.clone())
            {
                scope.spawn(move |scope| self.visit(scope, Visit::Path(path)));
            }
        }
    }
}

pub(crate) fn scan(file: &File, settings: &Settings, reach: Reach) -> Scanned {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = NameResolver::new(&arena).resolve(program);
    let references = referenced_classes(file.contents.as_ref(), program, &names, reach);
    let mut collecting = laravel::HookCollecting::default();
    let dynamic = match reach {
        Reach::Everything => dynamism(program, &names),
        Reach::Declarations => Dynamism::Absent,
    };
    if reach == Reach::Everything {
        laravel::HookCollector { names: &names }.walk_program(program, &mut collecting);
    }
    let mut metadata = scan_declared(&arena, file, program, &names, settings);
    let loaded = match reach {
        Reach::Everything => {
            metadata
                .set_file_signature(file.file_id(), build_file_signature(file, program, &names));
            loads(file, program, &names)
        }
        Reach::Declarations => Loads::default(),
    };
    return Scanned {
        metadata,
        references,
        hooks: collecting.hooks,
        dynamic,
        loads: loaded,
    };
}

fn unsettled(line: u32) -> Untyped {
    return Untyped {
        path: BOOTSTRAP.to_owned(),
        error: format!(
            "line {line} sets an application path opcov cannot evaluate, so the scripts are found from Laravel's default paths"
        ),
    };
}

fn unresolved(includer: &str, line: u32) -> Untyped {
    return Untyped {
        path: includer.to_owned(),
        error: format!(
            "line {line} loads a file whose path opcov cannot evaluate, so the uses in that file are not searched"
        ),
    };
}

enum Origin {
    Source(File, BTreeSet<String>, Dynamism),
    Declarations,
}

struct Part {
    name: Vec<u8>,
    metadata: CodebaseMetadata,
    hooks: Hooks,
    origin: Origin,
    fresh: Fresh,
    entry: Option<(Key, Vec<u8>)>,
}

fn settled(application: Option<&Application>) -> Followed {
    return Followed {
        unresolved: application
            .map_or(&[][..], Application::unresolved)
            .iter()
            .map(|line| return unsettled(*line))
            .collect(),
        views: Vec::new(),
        loaded: Vec::new(),
    };
}

fn provided(
    project: &Project,
    application: Option<&Application>,
    registered: &RegisteredProviders,
) -> Vec<Provided> {
    return application.map_or_else(Vec::new, |application| {
        return project.provided(application, registered.classes());
    });
}

fn scan_reachable(
    project: &Project,
    settings: &Settings,
    caching: Option<&Caching>,
    application: Option<&Application>,
    registered: &RegisteredProviders,
) -> Result<(Vec<Part>, Followed, Catalog), IndexError> {
    let root = project.root();
    let sources: Vec<File> = project
        .source_files()
        .par_iter()
        .map(|path| return load(project, path))
        .collect::<Result<_, _>>()?;
    let seen: Mutex<HashSet<PathBuf>> = Mutex::new(project.source_files().into_iter().collect());
    let looked_up: Mutex<HashSet<String>> = Mutex::new(HashSet::new());
    let always: Vec<PathBuf> = project
        .always()
        .iter()
        .filter(|path| return claim(&seen, (*path).clone()))
        .cloned()
        .collect();
    let scripts: Vec<PathBuf> = application
        .map_or_else(Vec::new, |application| return project.scripts(application))
        .into_iter()
        .filter(|path| return claim(&seen, path.clone()))
        .collect();
    let failures: Mutex<Vec<IndexError>> = Mutex::new(Vec::new());
    let scanned: Mutex<Vec<Part>> = Mutex::new(Vec::new());
    let pending: Mutex<Vec<Pending>> = Mutex::new(Vec::new());
    let deferred: Mutex<Vec<(PathBuf, Inclusion, Deferral)>> = Mutex::new(Vec::new());
    let followed: Mutex<Followed> = Mutex::new(settled(application));
    let provided = provided(project, application, registered);
    let walk = Walk {
        project,
        root,
        settings,
        caching,
        seen: &seen,
        looked_up: &looked_up,
        scanned: &scanned,
        failures: &failures,
        application,
        followed: &followed,
        pending: &pending,
        deferred: &deferred,
    };
    let executed: Vec<PathBuf> = registered
        .files()
        .iter()
        .filter(|path| return claim(&seen, (*path).clone()))
        .cloned()
        .collect();
    let aliases = laravel::aliases_stub(project)?;
    rayon::scope(|scope| {
        for file in sources {
            scope.spawn(|scope| walk.visit(scope, Visit::Source(file)));
        }
        for path in always {
            scope.spawn(|scope| walk.visit(scope, Visit::Path(path)));
        }
        for path in &scripts {
            scope.spawn(|scope| walk.visit_script(scope, path));
        }
        for path in executed {
            scope.spawn(|scope| walk.visit(scope, Visit::Executed(path)));
        }
        if let Some(application) = application {
            for loader in &provided {
                walk.include(
                    scope,
                    application,
                    &loader.file,
                    loader.inclusions.clone(),
                    Some(&loader.late),
                );
            }
        }
        scope.spawn(|scope| walk.visit(scope, Visit::Loaded(aliases)));
    });
    if let Some(application) = application {
        walk.follow_calls(application, &provided);
    }
    let catalog = walk.templates(registered);
    if let Some(failure) = failures
        .into_inner()
        .unwrap_or_else(std::sync::PoisonError::into_inner)
        .into_iter()
        .min_by(|left, right| return left.path().cmp(&right.path()))
    {
        return Err(failure);
    }
    let mut parts = scanned
        .into_inner()
        .unwrap_or_else(std::sync::PoisonError::into_inner);
    parts.sort_by(|left, right| return left.name.cmp(&right.name));
    let mut followed = followed
        .into_inner()
        .unwrap_or_else(std::sync::PoisonError::into_inner);
    followed.unresolved.sort();
    followed.unresolved.dedup();
    followed.views.sort();
    followed.views.dedup();
    followed.loaded.sort();
    followed.loaded.dedup();
    return Ok((parts, followed, catalog));
}

fn templates(
    project: &Project,
    settings: &Settings,
    application: &Application,
    registered: &RegisteredProviders,
    parts: &[Part],
    paths: &[ViewPath],
) -> Result<views::Compilation, IndexError> {
    let mut hooks = ViewHooks::default();
    let mut invalid = Vec::new();
    for part in parts {
        let (_, rejected) = part.hooks.views().directives();
        invalid.extend(rejected.into_iter().map(|error| {
            return Untyped {
                path: String::from_utf8_lossy(&part.name).into_owned(),
                error: format!("Laravel rejects the Blade directive this file registers: {error}"),
            };
        }));
        hooks.extend(part.hooks.views().clone());
    }
    let metadata: Vec<&CodebaseMetadata> = parts.iter().map(|part| return &part.metadata).collect();
    let providers: Vec<String> = registered.classes().map(str::to_owned).collect();
    let mut compilation = views::compile(
        project,
        application,
        settings,
        &hooks,
        paths,
        &providers,
        &metadata,
    )?;
    compilation.untyped.extend(invalid);
    return Ok(compilation);
}

fn positions(sources: &[Source]) -> HashMap<String, usize> {
    return sources
        .iter()
        .enumerate()
        .map(|(position, source)| return (source.path.clone(), position))
        .collect();
}

pub(crate) fn merged_hooks(sources: &[Source]) -> Hooks {
    let mut hooks = Hooks::default();
    for source in sources {
        hooks.extend(source.record.hooks.clone());
    }
    return hooks;
}

fn bootstrap(project: &Project) -> Result<Option<File>, IndexError> {
    return match load(project, &project.root().join(BOOTSTRAP)) {
        Ok(file) => Ok(Some(file)),
        Err(IndexError::Read { error, .. }) if error.kind() == std::io::ErrorKind::NotFound => {
            Ok(None)
        }
        Err(error) => Err(error),
    };
}

pub(crate) fn application(project: &Project) -> Result<Option<Application>, IndexError> {
    return project.application().map_err(|error| {
        return IndexError::Read {
            path: project.root().join(BOOTSTRAP),
            error,
        };
    });
}

pub(crate) fn collect_listeners(
    context: &Context<'_>,
    sources: &[Source],
    bootstrap: Option<&File>,
    registered: &RegisteredProviders,
) -> Listeners {
    let files: Vec<&File> = sources.iter().map(|source| return &source.file).collect();
    let marked: Vec<&File> = sources
        .iter()
        .filter(|source| {
            return source.record.hooks.registers_listeners()
                && bootstrap.is_none_or(|bootstrap| return bootstrap.name != source.file.name);
        })
        .map(|source| return &source.file)
        .collect();
    return Listeners::collect(
        context,
        &ListenerSources {
            files: &files,
            marked: &marked,
            bootstrap,
            registered,
        },
    );
}

fn lock_digest(project: &Project) -> Result<Option<Digest>, IndexError> {
    let path = project.lock_file();
    return match project.read(&path) {
        Ok(bytes) => Ok(Some(digest(&bytes))),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(error) => Err(IndexError::Read { path, error }),
    };
}

fn sourced(parts: Vec<Part>, metadata: &mut CodebaseMetadata) -> Vec<Source> {
    let mut owned: Vec<(File, CodebaseMetadata, BTreeSet<String>, Hooks, Dynamism)> = Vec::new();
    for part in parts {
        match part.origin {
            Origin::Source(file, references, dynamic) => {
                metadata.extend_ref(&part.metadata);
                owned.push((file, part.metadata, references, part.hooks, dynamic));
            }
            Origin::Declarations => metadata.extend(part.metadata),
        }
    }
    return owned
        .into_iter()
        .map(|(file, part, references, hooks, dynamic)| {
            let record = Record {
                keys: part.extract_owned_keys(metadata),
                signature: signature(&part),
                references,
                hooks,
                dynamic,
            };
            return Source::new(file, record);
        })
        .collect();
}

#[derive(Clone)]
pub(crate) struct Codebase {
    metadata: CodebaseMetadata,
    symbol_references: SymbolReferences,
}

impl Codebase {
    pub(crate) fn replace(
        &mut self,
        keys: &CodebaseEntryKeys,
        scanned: &CodebaseMetadata,
    ) -> CodebaseEntryKeys {
        self.metadata.remove_entries_by_keys(keys);
        self.metadata.extend_ref(scanned);
        return scanned.extract_owned_keys(&self.metadata);
    }
}

pub(crate) struct Derivation<'d> {
    pub(crate) project: &'d Project,
    pub(crate) settings: &'d Settings,
    pub(crate) sources: &'d [Source],
    pub(crate) bootstrap: Option<&'d File>,
    pub(crate) registered: &'d RegisteredProviders,
    pub(crate) base: ConfigurationBase,
    pub(crate) remembered: Option<&'d Remembered>,
}

pub(crate) struct Derived {
    pub(crate) metadata: CodebaseMetadata,
    pub(crate) symbol_references: SymbolReferences,
    pub(crate) registry: PluginRegistry,
    pub(crate) forwards: laravel::Forwards,
    pub(crate) hooks: Hooks,
    pub(crate) listeners: Listeners,
    pub(crate) trait_users: TraitUsers,
    pub(crate) inferred: Inferred,
    pub(crate) untyped: Vec<Untyped>,
    pub(crate) registrations: Registrations,
    pub(crate) packages: laravel::Packages,
    pub(crate) models: usize,
    pub(crate) facades: usize,
    pub(crate) fresh: Unshared,
    pub(crate) exact: Exact,
    pub(crate) supplied: Supplied,
    pub(crate) remembrance: Option<Remembrance>,
}

fn relation_macro(
    metadata: &CodebaseMetadata,
    registrations: &laravel::Collected,
    method: &[u8],
) -> bool {
    let relation = crate::eloquent::RELATION.as_bytes();
    if metadata.get_declaring_method(relation, method).is_some() {
        return false;
    }
    return registrations
        .macros_naming(&String::from_utf8_lossy(method), |mixin| {
            return metadata
                .get_declaring_method(mixin.as_bytes(), method)
                .is_some();
        })
        .iter()
        .any(|(holder, _)| {
            return holder.as_deref().is_none_or(|holder| {
                return metadata.is_instance_of(holder.as_bytes(), relation)
                    || metadata.is_instance_of(relation, holder.as_bytes());
            });
        });
}

fn distrust_relation_macros(metadata: &mut CodebaseMetadata, registrations: &laravel::Collected) {
    stubs::distrust_shadowed(metadata, |metadata, method| {
        return relation_macro(metadata, registrations, method);
    });
}

fn explicit_model_closures(sources: &[Source]) -> ExplicitModelClosures {
    return sources
        .iter()
        .flat_map(|source| {
            let file = source.file.file_id();
            return source
                .record
                .hooks
                .event_closures()
                .iter()
                .map(move |(offset, registered)| return ((file, offset), registered.clone()));
        })
        .collect();
}

pub(crate) fn derive(
    codebase: &Codebase,
    derivation: Derivation<'_>,
) -> Result<Derived, IndexError> {
    let Derivation {
        project,
        settings,
        sources,
        bootstrap,
        registered,
        base,
        remembered,
    } = derivation;
    let Codebase {
        mut metadata,
        mut symbol_references,
    } = codebase.clone();
    let unpatched = stubs::apply(&mut metadata);
    let files: Vec<&File> = sources.iter().map(|source| return &source.file).collect();
    let mut inferred = inferred::infer_types(&mut metadata, &files);
    populate_codebase(
        &mut metadata,
        &mut symbol_references,
        mago_word::WordSet::default(),
        HashSet::default(),
    );
    let guards = stubs::guards(&mut metadata);
    let hooks = merged_hooks(sources);
    distrust_relation_macros(&mut metadata, hooks.registrations());
    let roots =
        laravel::PluckRoots::new(&metadata, &hooks.models().holders().collect::<Vec<&str>>());
    let facts = laravel::apply(
        &mut metadata,
        settings,
        &files,
        project,
        bootstrap,
        registered,
        &sources
            .iter()
            .map(|source| return (&source.file, source.record.hooks.objects()))
            .collect::<Vec<_>>(),
    )?;
    let mut registry = facts.registry;
    registry.register_method_assertion_provider(guards);
    registry.register_method_provider(roots);
    let schema = crate::schema::built(project, &metadata, sources);
    registry.register_expression_hook(laravel::Plucked::new(schema));
    let forwards = facts.forwards;
    let trait_users = trait_users(&metadata);
    registry.register_expression_hook(TraitScope::new(trait_users.clone()));
    registry.register_expression_hook(ClosureParameters);
    registry.register_function_call_hook(KeptElements);
    registry.register_expression_hook(ModelClosures::new(
        trait_users.clone(),
        explicit_model_closures(sources),
    ));
    let registrations = Registrations::resolve(RegistrationInputs {
        codebase: &metadata,
        forwards: &forwards,
        containers: facts.containers,
        base,
        registered,
        sources,
    });
    let authenticated = registrations.authenticated(&metadata);
    registry.register_method_provider(AuthUsers(authenticated.clone()));
    registry.register_expression_hook(AuthUsers(authenticated));
    let remembrance = return_types(
        project,
        remembered,
        &mut metadata,
        &mut inferred,
        |metadata| {
            return inferred::infer_returns(metadata, &registry, settings, &files);
        },
    )?;
    let context = Context {
        metadata: &metadata,
        registry: &registry,
        settings,
    };
    let supplied = Supplied::collect(&context, sources);
    let listeners = collect_listeners(&context, sources, bootstrap, registered);
    let packages = laravel::Packages::collect(&context, sources, &registrations);
    return Ok(Derived {
        metadata,
        symbol_references,
        registry,
        forwards,
        hooks,
        listeners,
        trait_users,
        inferred,
        untyped: facts.untyped.into_iter().chain(unpatched).collect(),
        registrations,
        packages,
        models: facts.models,
        facades: facts.facades,
        fresh: facts.fresh,
        exact: facts.exact,
        supplied,
        remembrance,
    });
}

fn assign_returns(
    metadata: &mut CodebaseMetadata,
    returned: &Returned,
    inferred: &mut Inferred,
) -> Result<(), IndexError> {
    return inferred::assign_returns(metadata, returned, inferred).map_err(|(scope, name)| {
        return IndexError::Returns(CacheError::Corrupt(format!(
            "they type {}::{}, which the index does not declare",
            String::from_utf8_lossy(scope.as_bytes()),
            String::from_utf8_lossy(name.as_bytes())
        )));
    });
}

fn return_types(
    project: &Project,
    remembered: Option<&Remembered>,
    metadata: &mut CodebaseMetadata,
    inferred: &mut Inferred,
    infer: impl FnOnce(&mut CodebaseMetadata) -> Returned,
) -> Result<Option<Remembrance>, IndexError> {
    let Some(inputs) = project.observed() else {
        let returned = infer(metadata);
        assign_returns(metadata, &returned, inferred)?;
        return Ok(None);
    };
    if let Some(previous) = remembered.filter(|previous| return previous.inputs == inputs)
        && let Some(returned) = decode_compressed::<Returned>(&previous.returns)
    {
        assign_returns(metadata, &returned, inferred)?;
        return Ok(Some(Remembrance {
            remembered: previous.clone(),
            return_types: ReturnTypes::Recalled,
        }));
    }
    let returned = infer(metadata);
    assign_returns(metadata, &returned, inferred)?;
    return Ok(Some(Remembrance {
        remembered: Remembered {
            inputs,
            returns: encode_compressed(&returned).map_err(IndexError::Returns)?,
        },
        return_types: ReturnTypes::Inferred,
    }));
}

impl Index {
    pub fn build(project: &Project) -> Result<Self, IndexError> {
        return crate::parallel::analysed(|| return Self::built(project));
    }

    fn built(project: &Project) -> Result<Self, IndexError> {
        let settings = Settings::default();
        let bootstrap = bootstrap(project)?;
        let application = application(project)?;
        let registered = laravel::registered_providers(project, application.as_ref())?;
        let (parts, followed, catalog) =
            scan_reachable(project, &settings, None, application.as_ref(), &registered)?;
        let (index, _) = Self::assemble(
            project,
            settings,
            Scan {
                parts,
                bootstrap,
                registered,
                followed,
                views: catalog,
            },
            None,
        )?;
        return Ok(index);
    }

    pub fn build_cached(project: &Project, previous: ScanCache) -> Result<Build, IndexError> {
        return crate::parallel::analysed(|| return Self::built_cached(project, previous));
    }

    fn built_cached(project: &Project, mut previous: ScanCache) -> Result<Build, IndexError> {
        let project = &project.journaled();
        let settings = Settings::default();
        let lock = lock_digest(project)?;
        let mut cache = previous.emptied(lock);
        let (previous_entries, previous_vendor) = (previous.entries.len(), previous.vendor);
        let remembered = previous.returns.take();
        let caching = Caching::new(previous, lock);
        let bootstrap = bootstrap(project)?;
        let application = application(project)?;
        let registered = laravel::registered_providers(project, application.as_ref())?;
        let (mut parts, followed, catalog) = scan_reachable(
            project,
            &settings,
            Some(&caching),
            application.as_ref(),
            &registered,
        )?;
        let mut parsed = 0_usize;
        for part in &mut parts {
            if part.fresh == Fresh::Parsed {
                parsed = parsed.saturating_add(1);
            }
            if let Some((key, bytes)) = part.entry.take() {
                cache.entries.insert(key, bytes);
            }
        }
        let (index, remembrance) = Self::assemble(
            project,
            settings,
            Scan {
                parts,
                bootstrap,
                registered,
                followed,
                views: catalog,
            },
            remembered.as_ref(),
        )?;
        let returns = remembrance
            .as_ref()
            .map_or(ReturnTypes::Inferred, |remembrance| {
                return remembrance.return_types;
            });
        cache.returns = remembrance.map(|remembrance| return remembrance.remembered);
        let changed = parsed > 0
            || cache.entries.len() != previous_entries
            || cache.vendor != previous_vendor
            || cache.returns != remembered;
        return Ok(Build {
            index,
            cache,
            parsed,
            returns,
            changed,
        });
    }

    fn assemble(
        project: &Project,
        settings: Settings,
        scan: Scan,
        remembered: Option<&Remembered>,
    ) -> Result<(Self, Option<Remembrance>), IndexError> {
        let Scan {
            parts,
            bootstrap,
            registered,
            followed,
            views,
        } = scan;
        let root = project.root().to_path_buf();
        let scanned = parts.len();
        let Prelude {
            mut metadata,
            symbol_references,
            ..
        } = Prelude::decode(PRELUDE)
            .map_err(|error| return IndexError::Prelude(error.to_string()))?;
        stubs::declare(&mut metadata, &settings);
        let sources = sourced(parts, &mut metadata);
        let codebase = Codebase {
            metadata,
            symbol_references,
        };
        let derived = derive(
            &codebase,
            Derivation {
                project,
                settings: &settings,
                sources: &sources,
                bootstrap: bootstrap.as_ref(),
                registered: &registered,
                base: ConfigurationBase::load(project, application(project)?.as_ref())?,
                remembered,
            },
        )?;
        let views = views.with_listeners(
            &Context {
                metadata: &derived.metadata,
                registry: &derived.registry,
                settings: &settings,
            },
            &sources,
        );
        let positions = positions(&sources);
        let stats = IndexStats {
            scanned,
            sources: sources.len(),
            models: derived.models,
            facades: derived.facades,
        };
        let mut index = Self {
            metadata: derived.metadata,
            registry: derived.registry,
            settings,
            sources,
            forwards: derived.forwards,
            hooks: derived.hooks,
            listeners: derived.listeners,
            bootstrap,
            symbol_references: derived.symbol_references,
            trait_users: derived.trait_users,
            inferred: derived.inferred,
            untyped: derived.untyped,
            views,
            implied: Memo::new(),
            registrations: derived.registrations,
            packages: derived.packages,
            registered,
            followed,
            positions,
            routes: RouteTable::default(),
            codebase,
            fresh: derived.fresh,
            exact: Arc::new(derived.exact),
            supplied: derived.supplied,
            held: OnceLock::new(),
            root,
            stats,
        };
        index.routes = routing::table(project, &index)?;
        return Ok((index, derived.remembrance));
    }

    pub(crate) fn install(&mut self, derived: Derived) {
        let Derived {
            metadata,
            symbol_references,
            registry,
            forwards,
            hooks,
            listeners,
            trait_users,
            inferred,
            untyped,
            registrations,
            packages,
            models,
            facades,
            fresh,
            exact,
            supplied,
            remembrance: _,
        } = derived;
        self.fresh = fresh;
        self.exact = Arc::new(exact);
        self.supplied = supplied;
        self.held = OnceLock::new();
        self.metadata = metadata;
        self.symbol_references = symbol_references;
        self.registry = registry;
        self.forwards = forwards;
        self.hooks = hooks;
        self.listeners = listeners;
        self.trait_users = trait_users;
        self.inferred = inferred;
        self.untyped = untyped;
        self.registrations = registrations;
        self.packages = packages;
        self.stats.models = models;
        self.stats.facades = facades;
    }

    #[must_use]
    pub fn unresolved(&self) -> Vec<Untyped> {
        return self.followed.unresolved.clone();
    }

    #[must_use]
    pub fn views(&self) -> Vec<(Option<String>, PathBuf)> {
        return self
            .followed
            .views
            .iter()
            .filter(|view| return view.registration == Registration::Views)
            .map(|view| return (view.namespace.clone(), view.directory.clone()))
            .collect();
    }

    pub fn script_directories(
        &self,
        project: &Project,
    ) -> Result<Vec<(PathBuf, bool)>, IndexError> {
        let mut directories: Vec<(PathBuf, bool)> = self
            .scripts(project)
            .iter()
            .filter_map(|script| {
                return script
                    .parent()
                    .map(|parent| return (parent.to_path_buf(), false));
            })
            .collect();
        if let Some(application) = application(project)? {
            directories.push((application.config().to_path_buf(), true));
            directories.push((application.bootstrap().to_path_buf(), false));
            directories.push((application.migrations(), false));
        }
        directories.extend(
            self.views
                .directories()
                .iter()
                .map(|directory| return (directory.clone(), true)),
        );
        directories.sort();
        directories.dedup();
        return Ok(directories);
    }

    #[must_use]
    pub fn scripts(&self, project: &Project) -> Vec<PathBuf> {
        return self
            .sources
            .iter()
            .filter(|source| return self.views.template(&source.path).is_none())
            .map(|source| return self.root.join(&source.path))
            .filter(|path| {
                return !project
                    .scope()
                    .iter()
                    .any(|directory| return path.starts_with(directory));
            })
            .collect();
    }

    #[must_use]
    pub fn templates(&self) -> usize {
        return self.views.templates();
    }

    pub const fn stats(&self) -> IndexStats {
        return self.stats;
    }

    pub fn root(&self) -> &Path {
        return &self.root;
    }
}
