use std::cell::OnceCell;
use std::collections::{HashMap, HashSet};

use mago_allocator::LocalArena;
use mago_analyzer::Analyzer;
use mago_analyzer::analysis_result::AnalysisResult;
use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_analyzer::error::AnalysisError;
use mago_analyzer::plugin::PluginRegistry;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::reference::SymbolReferences;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_syntax::cst::Program;
use mago_syntax::parser::parse_file;

use crate::index::Index;

pub(crate) struct Context<'a> {
    pub(crate) metadata: &'a CodebaseMetadata,
    pub(crate) registry: &'a PluginRegistry,
    pub(crate) settings: &'a Settings,
}

impl Index {
    pub(crate) const fn context(&self) -> Context<'_> {
        return Context {
            metadata: &self.metadata,
            registry: &self.registry,
            settings: &self.settings,
        };
    }

    pub(crate) fn project_files(&self) -> HashSet<FileId> {
        return self
            .sources
            .iter()
            .map(|source| return source.file.file_id())
            .collect();
    }
}

fn analyse<'arena>(
    arena: &'arena LocalArena,
    context: &Context<'_>,
    file: &File,
    program: &'arena Program<'arena>,
    names: &ResolvedNames<'arena>,
) -> Result<AnalysisArtifacts, AnalysisError> {
    let mut result = AnalysisResult::new(SymbolReferences::new());
    return Analyzer::new(
        arena,
        file,
        names,
        context.metadata,
        context.registry,
        context.settings.clone(),
    )
    .with_editor_artifacts()
    .analyze_with_artifacts(program, &mut result);
}

struct Analysed<'a> {
    program: &'a Program<'a>,
    names: ResolvedNames<'a>,
    artifacts: Result<AnalysisArtifacts, AnalysisError>,
}

pub(crate) struct Analyses<'a> {
    pub(crate) context: &'a Context<'a>,
    arena: &'a LocalArena,
    files: HashMap<FileId, (&'a File, OnceCell<Analysed<'a>>)>,
}

impl<'a> Analyses<'a> {
    pub(crate) fn new(
        context: &'a Context<'a>,
        arena: &'a LocalArena,
        files: impl IntoIterator<Item = &'a File>,
    ) -> Self {
        return Self {
            context,
            arena,
            files: files
                .into_iter()
                .map(|file| return (file.file_id(), (file, OnceCell::new())))
                .collect(),
        };
    }

    pub(crate) fn file(&self, id: FileId) -> Option<&'a File> {
        return self.files.get(&id).map(|(file, _)| return *file);
    }

    pub(crate) fn with<R>(
        &self,
        file: &File,
        inspect: impl FnOnce(
            &Program<'_>,
            &ResolvedNames<'_>,
            Result<&AnalysisArtifacts, AnalysisError>,
        ) -> R,
    ) -> R {
        let Some((held, analysed)) = self.files.get(&file.file_id()) else {
            return with_analysis(self.context, file, inspect);
        };
        let analysed = analysed.get_or_init(|| {
            let program = parse_file(self.arena, held);
            let names = NameResolver::new(self.arena).resolve(program);
            let artifacts = analyse(&LocalArena::new(), self.context, held, program, &names);
            return Analysed {
                program,
                names,
                artifacts,
            };
        });
        return inspect(
            analysed.program,
            &analysed.names,
            analysed.artifacts.as_ref().map_err(Clone::clone),
        );
    }
}

pub(crate) fn with_analysis<R>(
    context: &Context<'_>,
    file: &File,
    inspect: impl FnOnce(
        &Program<'_>,
        &ResolvedNames<'_>,
        Result<&AnalysisArtifacts, AnalysisError>,
    ) -> R,
) -> R {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = NameResolver::new(&arena).resolve(program);
    let analysed = analyse(&arena, context, file, program, &names);
    return inspect(program, &names, analysed.as_ref().map_err(Clone::clone));
}
