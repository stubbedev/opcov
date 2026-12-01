use std::collections::{BTreeSet, HashSet};
use std::path::Path;
use std::sync::{Arc, OnceLock};

use mago_allocator::LocalArena;
use mago_codex::populator::populate_codebase_after_body_edit;
use mago_codex::symbol::SymbolIdentifier;
use mago_database::file::{File, FileId};
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;
use mago_word::{WordSet, empty_word};
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use crate::index::{
    Index, IndexError, Record, Scanned, Source, application, collect_listeners, load, merged_hooks,
    scan, signature,
};
use crate::laravel;
use crate::laravel::routing;
use crate::project::{Application, BOOTSTRAP, Loads, Project, Resolved, loads, may_include};
use crate::references::Reach;
use crate::unaffected::declares_in;

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Refresh {
    Unchanged,
    Updated(Vec<String>),
    Rebuild(String),
}

enum Edit {
    Same,
    Body(usize, File, Box<Scanned>),
}

fn included(file: &File) -> Loads {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = NameResolver::new(&arena).resolve(program);
    return loads(file, program, &names);
}

fn mentions_listing(contents: &[u8]) -> bool {
    return LISTINGS.iter().any(|listing| {
        return contents
            .windows(listing.len())
            .any(|window| return window.eq_ignore_ascii_case(listing));
    });
}

const COMPOSER_MANIFEST: &str = "composer.json";
const LISTINGS: [&[u8]; 5] = [b"glob", b"scandir", b"files", b"finder", b"migrations"];

impl Index {
    fn reads(&self, project: &Project, application: Option<&Application>, relative: &str) -> bool {
        let absolute = project.root().join(relative);
        let scripted = application.is_some_and(|application| {
            return absolute.starts_with(application.config())
                || application.providers() == Some(absolute.as_path())
                || absolute.parent() == Some(application.migrations().as_path())
                || self.listed(project, application, &absolute);
        });
        return scripted
            || project
                .scope()
                .iter()
                .any(|directory| return absolute.starts_with(directory))
            || declares_in(
                &self.metadata,
                &BTreeSet::from([FileId::new(relative.as_bytes())]),
            );
    }

    fn listed(&self, project: &Project, application: &Application, absolute: &Path) -> bool {
        return self.sources.par_iter().any(|source| {
            if !mentions_listing(source.file.contents.as_ref()) {
                return false;
            }
            let includer = project.root().join(&source.path);
            return included(&source.file)
                .inclusions
                .iter()
                .filter(|inclusion| return inclusion.lists())
                .any(|inclusion| {
                    return matches!(
                        project.resolve(application, &includer, inclusion, None),
                        Resolved::Files(files) if files.iter().any(|file| return file == absolute)
                    );
                });
        });
    }

    fn declared(&self, source: &Source) -> Vec<String> {
        return source
            .record
            .keys
            .class_like_names
            .iter()
            .map(|name| {
                return self.metadata.class_likes.get(name).map_or_else(
                    || return name.to_string(),
                    |class| {
                        return class.original_name.to_string();
                    },
                );
            })
            .collect();
    }

    fn feeds_inclusions(&self, source: &Source) -> Option<String> {
        return self.declared(source).into_iter().find(|class| {
            return self.sources.par_iter().any(|other| {
                return other.path != source.path
                    && other
                        .record
                        .references
                        .iter()
                        .any(|referenced| return referenced.eq_ignore_ascii_case(class))
                    && may_include(other.file.contents.as_ref())
                    && included(&other.file)
                        .inclusions
                        .iter()
                        .any(|inclusion| return inclusion.names_class(class));
            });
        });
    }

    fn classify(
        &self,
        project: &Project,
        application: Option<&Application>,
        relative: &str,
    ) -> Result<Result<Edit, String>, IndexError> {
        if relative == BOOTSTRAP {
            return Ok(Err(format!(
                "{relative} changed, which configures the application and the scripts it loads"
            )));
        }
        if project.root().join(relative) == project.installed() || relative == COMPOSER_MANIFEST {
            return Ok(Err(format!(
                "{relative} changed, which lists the packages and the providers they register"
            )));
        }
        if self.views.holds(&project.root().join(relative)) {
            return Ok(Err(format!(
                "{relative} is a Blade template, which compiles against every view registration"
            )));
        }
        let Some(position) = self.positions.get(relative).copied() else {
            if !self.reads(project, application, relative) {
                return Ok(Ok(Edit::Same));
            }
            return Ok(Err(format!("{relative} is not an indexed project source")));
        };
        let Some(source) = self.sources.get(position) else {
            return Ok(Err(format!("{relative} is not an indexed project source")));
        };
        let file = match load(project, &project.root().join(relative)) {
            Ok(file) => file,
            Err(IndexError::Read { error, .. }) if error.kind() == std::io::ErrorKind::NotFound => {
                return Ok(Err(format!("{relative} was deleted")));
            }
            Err(error) => return Err(error),
        };
        if file.contents == source.file.contents {
            return Ok(Ok(Edit::Same));
        }
        let scanned = scan(&file, &self.settings, Reach::Everything);
        if signature(&scanned.metadata) != source.record.signature {
            return Ok(Err(format!("{relative} changed a declaration")));
        }
        if scanned.loads != included(&source.file) {
            return Ok(Err(format!(
                "{relative} changed which files the application loads"
            )));
        }
        if let Some(class) = self.feeds_inclusions(source) {
            return Ok(Err(format!(
                "{relative} declares {class}, which names a file the application loads"
            )));
        }
        if let Some(class) = self
            .declared(source)
            .into_iter()
            .find(|class| return laravel::derives_facts_from_body(&self.metadata, class))
        {
            return Ok(Err(format!(
                "{relative} declares {class}, from which the framework facts are derived"
            )));
        }
        if scanned.hooks.objects().built() != source.record.hooks.objects().built() {
            return Ok(Err(format!(
                "{relative} changed which classes it constructs, which decides the constructor parameters the container fills"
            )));
        }
        let reaches_new = scanned.references.iter().any(|class| {
            return !source.record.references.contains(class)
                && !self.metadata.class_like_exists(class.as_bytes())
                && project.class_file(class).is_some();
        });
        if reaches_new {
            return Ok(Err(format!(
                "{relative} reaches a class the index has not scanned"
            )));
        }
        return Ok(Ok(Edit::Body(position, file, Box::new(scanned))));
    }

    fn apply_body_edit(&mut self, position: usize, file: File, scanned: Box<Scanned>) {
        let Some(source) = self.sources.get(position) else {
            return;
        };
        let classes: Vec<String> = scanned
            .metadata
            .class_likes
            .values()
            .map(|class| return class.original_name.to_string())
            .collect();
        self.metadata.remove_entries_by_keys(&source.record.keys);
        self.metadata.extend_ref(&scanned.metadata);
        let keys = scanned.metadata.extract_owned_keys(&self.metadata);
        let dirty: HashSet<SymbolIdentifier, _> = keys
            .function_like_keys
            .iter()
            .copied()
            .chain(
                keys.class_like_names
                    .iter()
                    .map(|name| return (*name, empty_word())),
            )
            .chain(
                keys.constant_names
                    .iter()
                    .map(|name| return (*name, empty_word())),
            )
            .collect();
        let edited: BTreeSet<_> = keys.class_like_names.iter().copied().collect();
        let safe: WordSet = self
            .metadata
            .class_likes
            .keys()
            .filter(|name| return !edited.contains(*name))
            .copied()
            .collect();
        populate_codebase_after_body_edit(
            &mut self.metadata,
            &mut self.symbol_references,
            safe,
            dirty,
        );
        self.forwards
            .extend(laravel::reinstall_models(&mut self.metadata, &classes));
        let record = Record {
            keys,
            signature: signature(&scanned.metadata),
            references: scanned.references,
            hooks: scanned.hooks,
            dynamic: scanned.dynamic,
        };
        if let Some(slot) = self.sources.get_mut(position) {
            *slot = Source::new(file, record);
        }
    }

    pub fn refresh(&mut self, project: &Project, changed: &[&Path]) -> Result<Refresh, IndexError> {
        let application = application(project)?;
        let mut edits = Vec::new();
        for path in changed {
            let relative = path
                .strip_prefix(project.root())
                .unwrap_or(path)
                .to_string_lossy()
                .into_owned();
            match self.classify(project, application.as_ref(), &relative)? {
                Ok(Edit::Same) => {}
                Ok(Edit::Body(position, file, scanned)) => {
                    edits.push((relative, position, file, scanned));
                }
                Err(reason) => return Ok(Refresh::Rebuild(reason)),
            }
        }
        if edits.is_empty() {
            return Ok(Refresh::Unchanged);
        }
        let mut updated = Vec::new();
        let mut reshaped = false;
        for (relative, position, file, scanned) in edits {
            reshaped |= self.sources.get(position).is_none_or(|source| {
                return source.record.hooks.objects().bodies() != scanned.hooks.objects().bodies();
            });
            self.apply_body_edit(position, file, scanned);
            updated.push(relative);
        }
        if reshaped {
            for source in &mut self.sources {
                source.facts = Arc::new(OnceLock::new());
            }
        }
        self.hooks = merged_hooks(&self.sources);
        self.views.forget_data();
        self.implied = OnceLock::new();
        self.routes = routing::table(project, self)?;
        self.listeners = collect_listeners(
            &self.context(),
            &self.sources,
            self.bootstrap.as_ref(),
            &self.registered,
        );
        self.registrations =
            self.registrations
                .refreshed(&self.metadata, &self.registered, &self.sources);
        self.packages =
            laravel::Packages::collect(&self.context(), &self.sources, &self.registrations);
        updated.sort();
        return Ok(Refresh::Updated(updated));
    }
}
