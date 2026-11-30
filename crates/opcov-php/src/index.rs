use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::path::{Path, PathBuf};

use mago_allocator::LocalArena;
use mago_analyzer::plugin::PluginRegistry;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::{CodebaseEntryKeys, CodebaseMetadata};
use mago_codex::populator::populate_codebase;
use mago_codex::reference::SymbolReferences;
use mago_codex::scanner::scan_program;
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
    CacheError, Digest, Key, ScanCache, Stamp, decode_scanned, digest, encode_scanned,
};
use crate::consumers::Untyped;
use crate::facts::FileFacts;
use crate::hierarchy::{TraitUsers, trait_users};
use crate::inferred::{self, Inferred};
use crate::laravel;
use crate::laravel::{Hooks, ListenerSources, Listeners};
use crate::project::{
    Application, BOOTSTRAP, CallSite, Inclusion, Loading, Loads, Project, Resolved, loads,
};
use crate::references::{Reach, referenced_classes};
use crate::sites::names_members_dynamically;
use crate::trait_scope::TraitScope;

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
        };
    }
}

impl std::error::Error for IndexError {}

impl IndexError {
    fn path(&self) -> Option<&Path> {
        return match self {
            Self::Read { path, .. } => Some(path),
            Self::Prelude(_) | Self::Cache { .. } => None,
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
    pub(crate) symbol_references: SymbolReferences,
    pub(crate) trait_users: TraitUsers,
    pub(crate) inferred: Inferred,
    pub(crate) positions: HashMap<String, usize>,
    pub(crate) untyped: Vec<Untyped>,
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
    pub(crate) dynamic: bool,
}

pub(crate) struct Source {
    pub(crate) file: File,
    pub(crate) path: String,
    pub(crate) facts: Arc<OnceLock<FileFacts>>,
    pub(crate) record: Record,
}

impl Source {
    pub(crate) fn new(file: File, record: Record) -> Self {
        let path = String::from_utf8_lossy(file.name.as_ref()).into_owned();
        return Self {
            file,
            path,
            facts: Arc::new(OnceLock::new()),
            record,
        };
    }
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

pub(crate) fn load(project: &Project, path: &Path) -> Result<File, IndexError> {
    let content = project.read(path).map_err(|error| {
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

#[derive(serde::Serialize, serde::Deserialize)]
pub(crate) struct Scanned {
    pub(crate) metadata: CodebaseMetadata,
    pub(crate) references: BTreeSet<String>,
    pub(crate) hooks: Hooks,
    pub(crate) dynamic: bool,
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

#[derive(Debug)]
pub struct Build {
    pub index: Index,
    pub cache: ScanCache,
    pub parsed: usize,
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
        let scanned = decode_scanned(&bytes)?;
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
        let bytes = encode_scanned(&scanned).map_err(|error| {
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
    unresolved: &'a Mutex<Vec<Untyped>>,
    called: &'a Mutex<Vec<(PathBuf, Inclusion)>>,
    calls: &'a Mutex<Vec<(PathBuf, CallSite)>>,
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

    fn obtain_path(&self, path: &Path) -> Result<Obtained, IndexError> {
        let reach = Reach::Declarations;
        if let Some(caching) = self.caching
            && caching.vendor
            && self.project.is_vendored(path)
        {
            let key = Key {
                name: logical_name(self.root, path),
                reach,
                stamp: Stamp::Vendor,
            };
            if let Some(obtained) = caching.reuse(&key) {
                return Ok(obtained);
            }
            let file = load(self.project, path)?;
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

    fn include<'scope>(
        &'scope self,
        scope: &rayon::Scope<'scope>,
        application: &Application,
        includer: &str,
        loads: Loads,
    ) {
        let path = self.root.join(includer);
        locked(self.calls).extend(
            loads
                .calls
                .into_iter()
                .map(|call| return (path.clone(), call)),
        );
        for inclusion in loads.inclusions {
            if inclusion.takes_arguments() {
                locked(self.called).push((path.clone(), inclusion));
                continue;
            }
            match self.project.resolve(application, &path, &inclusion) {
                Resolved::Files(files) => {
                    for file in self.claimed(files) {
                        scope.spawn(move |scope| self.visit_script(scope, &file));
                    }
                }
                Resolved::Unknown if inclusion.loading == Loading::Certain => {
                    locked(self.unresolved).push(unresolved(includer, inclusion.line));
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

    fn settle(&self, application: &Application) -> Vec<PathBuf> {
        let calls = locked(self.calls).clone();
        let called = locked(self.called).clone();
        let mut fresh = Vec::new();
        for (includer, inclusion) in &called {
            let found = self
                .project
                .resolve_called(application, includer, inclusion, &calls);
            fresh.extend(self.claimed(found.files));
        }
        return fresh;
    }

    fn report_called(&self, application: &Application) {
        let calls = locked(self.calls).clone();
        let called = locked(self.called).clone();
        let mut reports = Vec::new();
        for (includer, inclusion) in &called {
            let found = self
                .project
                .resolve_called(application, includer, inclusion, &calls);
            if !found.matched && inclusion.loading == Loading::Certain {
                reports.push(unresolved(
                    &logical_name(self.root, includer),
                    inclusion.line,
                ));
            }
            reports.extend(found.unresolved.iter().map(|(caller, line)| {
                return unresolved(&logical_name(self.root, caller), *line);
            }));
        }
        locked(self.unresolved).extend(reports);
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
            Visit::Path(path) => self.obtain_path(path),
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
            self.include(scope, application, &file_name(file), loads);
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
            Visit::Path(path) => (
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
    let dynamic = reach == Reach::Everything && names_members_dynamically(program);
    if reach == Reach::Everything {
        laravel::HookCollector { names: &names }.walk_program(program, &mut collecting);
    }
    let mut metadata = scan_program(&arena, file, program, &names, settings.version);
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
    Source(File, BTreeSet<String>, bool),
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

fn scan_reachable(
    project: &Project,
    settings: &Settings,
    caching: Option<&Caching>,
    application: Option<&Application>,
) -> Result<(Vec<Part>, Vec<Untyped>), IndexError> {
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
    let called: Mutex<Vec<(PathBuf, Inclusion)>> = Mutex::new(Vec::new());
    let calls: Mutex<Vec<(PathBuf, CallSite)>> = Mutex::new(Vec::new());
    let unresolved: Mutex<Vec<Untyped>> = Mutex::new(
        application
            .map_or(&[][..], Application::unresolved)
            .iter()
            .map(|line| return unsettled(*line))
            .collect(),
    );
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
        unresolved: &unresolved,
        called: &called,
        calls: &calls,
    };
    let aliases = laravel::aliases_stub(root)?;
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
        scope.spawn(|scope| walk.visit(scope, Visit::Loaded(aliases)));
    });
    if let Some(application) = application {
        loop {
            let fresh = walk.settle(application);
            if fresh.is_empty() {
                break;
            }
            rayon::scope(|scope| {
                for path in &fresh {
                    scope.spawn(|scope| walk.visit_script(scope, path));
                }
            });
        }
        walk.report_called(application);
    }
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
    let mut unresolved = unresolved
        .into_inner()
        .unwrap_or_else(std::sync::PoisonError::into_inner);
    unresolved.sort();
    unresolved.dedup();
    return Ok((parts, unresolved));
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
        },
    );
}

fn lock_digest(project: &Project) -> Result<Option<Digest>, IndexError> {
    let path = project.lock_file();
    return match std::fs::read(&path) {
        Ok(bytes) => Ok(Some(digest(&bytes))),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(error) => Err(IndexError::Read { path, error }),
    };
}

impl Index {
    pub fn build(project: &Project) -> Result<Self, IndexError> {
        let settings = Settings::default();
        let bootstrap = bootstrap(project)?;
        let application = application(project)?;
        let (parts, unresolved) = scan_reachable(project, &settings, None, application.as_ref())?;
        return Ok(Self::assemble(project, settings, parts, bootstrap)?.unresolved(unresolved));
    }

    pub fn build_cached(project: &Project, previous: ScanCache) -> Result<Build, IndexError> {
        let settings = Settings::default();
        let lock = lock_digest(project)?;
        let mut cache = previous.emptied(lock);
        let (previous_entries, previous_vendor) = (previous.entries.len(), previous.vendor);
        let caching = Caching::new(previous, lock);
        let bootstrap = bootstrap(project)?;
        let application = application(project)?;
        let (mut parts, unresolved) =
            scan_reachable(project, &settings, Some(&caching), application.as_ref())?;
        let mut parsed = 0_usize;
        for part in &mut parts {
            if part.fresh == Fresh::Parsed {
                parsed = parsed.saturating_add(1);
            }
            if let Some((key, bytes)) = part.entry.take() {
                cache.entries.insert(key, bytes);
            }
        }
        let index = Self::assemble(project, settings, parts, bootstrap)?.unresolved(unresolved);
        let changed = parsed > 0
            || cache.entries.len() != previous_entries
            || cache.vendor != previous_vendor;
        return Ok(Build {
            index,
            cache,
            parsed,
            changed,
        });
    }

    fn assemble(
        project: &Project,
        settings: Settings,
        parts: Vec<Part>,
        bootstrap: Option<File>,
    ) -> Result<Self, IndexError> {
        let root = project.root().to_path_buf();
        let scanned = parts.len();
        let Prelude {
            mut metadata,
            mut symbol_references,
            ..
        } = Prelude::decode(PRELUDE)
            .map_err(|error| return IndexError::Prelude(error.to_string()))?;
        let mut owned: Vec<(File, CodebaseMetadata, BTreeSet<String>, Hooks, bool)> = Vec::new();
        for part in parts {
            match part.origin {
                Origin::Source(file, references, dynamic) => {
                    metadata.extend_ref(&part.metadata);
                    owned.push((file, part.metadata, references, part.hooks, dynamic));
                }
                Origin::Declarations => metadata.extend(part.metadata),
            }
        }
        let sources: Vec<Source> = owned
            .into_iter()
            .map(|(file, part, references, hooks, dynamic)| {
                let record = Record {
                    keys: part.extract_owned_keys(&metadata),
                    signature: signature(&part),
                    references,
                    hooks,
                    dynamic,
                };
                return Source::new(file, record);
            })
            .collect();
        let files: Vec<&File> = sources.iter().map(|source| return &source.file).collect();
        let inferred = inferred::infer_types(&mut metadata, &files);
        populate_codebase(
            &mut metadata,
            &mut symbol_references,
            mago_word::WordSet::default(),
            HashSet::default(),
        );
        let files: Vec<&File> = sources.iter().map(|source| return &source.file).collect();
        let facts = laravel::apply(
            &mut metadata,
            &settings,
            &files,
            project,
            bootstrap.as_ref(),
        )?;
        let mut registry = facts.registry;
        let forwards = facts.forwards;
        let trait_users = trait_users(&metadata);
        registry.register_expression_hook(TraitScope::new(trait_users.clone()));
        let hooks = merged_hooks(&sources);
        let listeners = collect_listeners(
            &Context {
                metadata: &metadata,
                registry: &registry,
                settings: &settings,
            },
            &sources,
            bootstrap.as_ref(),
        );
        let positions = sources
            .iter()
            .enumerate()
            .map(|(position, source)| return (source.path.clone(), position))
            .collect();
        let stats = IndexStats {
            scanned,
            sources: sources.len(),
            models: facts.models,
            facades: facts.facades,
        };
        return Ok(Self {
            metadata,
            registry,
            settings,
            sources,
            forwards,
            hooks,
            listeners,
            bootstrap,
            symbol_references,
            trait_users,
            inferred,
            untyped: facts.untyped,
            positions,
            root,
            stats,
        });
    }

    fn unresolved(mut self, unresolved: Vec<Untyped>) -> Self {
        self.untyped.extend(unresolved);
        self.untyped.sort();
        self.untyped.dedup();
        return self;
    }

    #[must_use]
    pub fn scripts(&self, project: &Project) -> Vec<PathBuf> {
        return self
            .sources
            .iter()
            .map(|source| return self.root.join(&source.path))
            .filter(|path| {
                return !project
                    .scope()
                    .iter()
                    .any(|directory| return path.starts_with(directory));
            })
            .collect();
    }

    pub const fn stats(&self) -> IndexStats {
        return self.stats;
    }

    pub fn root(&self) -> &Path {
        return &self.root;
    }
}
