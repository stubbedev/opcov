use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;
use std::sync::Arc;

use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::class_like::ClassLikeMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_database::file::{File, FileId};
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use crate::index::{
    Derivation, Index, IndexError, Record, Scanned, Source, application, derive, load, scan,
    signature,
};
use crate::laravel;
use crate::laravel::routing;
use crate::parallel::Memo;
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

type Edits = BTreeMap<usize, (File, Box<Scanned>)>;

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
            .find(|class| return laravel::is_service_provider(&self.metadata, class))
        {
            return Ok(Err(format!(
                "{relative} declares {class}, a service provider, which decides the providers Laravel registers and the scripts and views it loads"
            )));
        }
        if scanned.hooks.views() != source.record.hooks.views() {
            return Ok(Err(format!(
                "{relative} changed what it renders or registers with the view factory, which the templates are compiled against"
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

    fn swap_sources(&mut self, mut edits: Edits) -> BTreeMap<usize, Source> {
        let mut previous = BTreeMap::new();
        for (position, slot) in self.sources.iter_mut().enumerate() {
            let Some((file, scanned)) = edits.remove(&position) else {
                continue;
            };
            let Scanned {
                metadata,
                references,
                hooks,
                dynamic,
                ..
            } = *scanned;
            let record = Record {
                keys: self.codebase.replace(&slot.record.keys, &metadata),
                signature: signature(&metadata),
                references,
                hooks,
                dynamic,
            };
            previous.insert(position, std::mem::replace(slot, Source::new(file, record)));
        }
        return previous;
    }

    fn restore_sources(&mut self, previous: BTreeMap<usize, Source>) {
        let rescanned: Edits = previous
            .into_iter()
            .map(|(position, source)| {
                let scanned = scan(&source.file, &self.settings, Reach::Everything);
                return (position, (source.file, Box::new(scanned)));
            })
            .collect();
        self.swap_sources(rescanned);
    }

    pub fn refresh(&mut self, project: &Project, changed: &[&Path]) -> Result<Refresh, IndexError> {
        return crate::parallel::analysed(|| return self.refreshed(project, changed));
    }

    fn refreshed(&mut self, project: &Project, changed: &[&Path]) -> Result<Refresh, IndexError> {
        let application = application(project)?;
        let mut edits = Edits::new();
        let mut updated = Vec::new();
        for path in changed {
            let relative = path
                .strip_prefix(project.root())
                .unwrap_or(path)
                .to_string_lossy()
                .into_owned();
            match self.classify(project, application.as_ref(), &relative)? {
                Ok(Edit::Same) => {}
                Ok(Edit::Body(position, file, scanned)) => {
                    edits.insert(position, (file, scanned));
                    updated.push(relative);
                }
                Err(reason) => return Ok(Refresh::Rebuild(reason)),
            }
        }
        if edits.is_empty() {
            return Ok(Refresh::Unchanged);
        }
        let previous = self.swap_sources(edits);
        let derived = match derive(
            &self.codebase,
            Derivation {
                project,
                settings: &self.settings,
                sources: &self.sources,
                bootstrap: self.bootstrap.as_ref(),
                registered: &self.registered,
                base: self.registrations.base().clone(),
                remembered: None,
            },
        ) {
            Ok(derived) => derived,
            Err(error) => {
                self.restore_sources(previous);
                return Err(error);
            }
        };
        let reshaped = previous.iter().any(|(position, source)| {
            return self.sources.get(*position).is_none_or(|edited| {
                return edited.record.hooks.objects().bodies()
                    != source.record.hooks.objects().bodies();
            });
        });
        let stale = reshaped
            || self.fresh != derived.fresh
            || *self.exact != derived.exact
            || self.supplied != derived.supplied
            || types_changed(&self.metadata, &derived.metadata);
        self.install(derived);
        if stale {
            for source in &mut self.sources {
                source.facts = Arc::new(Memo::new());
            }
        }
        let mut views = std::mem::take(&mut self.views);
        views.forget_data();
        self.views = views.with_listeners(&self.context(), &self.sources);
        self.implied = Memo::new();
        self.routes = routing::table(project, self)?;
        updated.sort();
        updated.dedup();
        return Ok(Refresh::Updated(updated));
    }
}

fn same_type(before: Option<&TypeMetadata>, after: Option<&TypeMetadata>) -> bool {
    return match (before, after) {
        (None, None) => true,
        (Some(before), Some(after)) => {
            before.type_union == after.type_union
                && before.from_docblock == after.from_docblock
                && before.inferred == after.inferred
        }
        _ => false,
    };
}

fn same_function(before: &FunctionLikeMetadata, after: &FunctionLikeMetadata) -> bool {
    return before.flags == after.flags
        && same_type(
            before.return_type_metadata.as_ref(),
            after.return_type_metadata.as_ref(),
        )
        && before.parameters.len() == after.parameters.len()
        && before
            .parameters
            .iter()
            .zip(&after.parameters)
            .all(|(before, after)| {
                return same_type(before.type_metadata.as_ref(), after.type_metadata.as_ref());
            });
}

fn same_properties(before: &ClassLikeMetadata, after: &ClassLikeMetadata) -> bool {
    return before.properties.len() == after.properties.len()
        && before.properties.iter().all(|(name, property)| {
            return after.properties.get(name).is_some_and(|other| {
                return same_type(
                    property.type_metadata.as_ref(),
                    other.type_metadata.as_ref(),
                );
            });
        });
}

fn types_changed(before: &CodebaseMetadata, after: &CodebaseMetadata) -> bool {
    return before.function_likes.len() != after.function_likes.len()
        || before.class_likes.len() != after.class_likes.len()
        || before.function_likes.iter().any(|(key, function)| {
            return after
                .function_likes
                .get(key)
                .is_none_or(|other| return !same_function(function, other));
        })
        || before.class_likes.iter().any(|(name, class)| {
            return after
                .class_likes
                .get(name)
                .is_none_or(|other| return !same_properties(class, other));
        });
}
