use std::collections::{BTreeMap, BTreeSet};

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_analyzer::plugin::PluginRegistry;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::{FunctionLikeKind, FunctionLikeMetadata};
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::combine_union_types;
use mago_codex::ttype::combiner::CombinerOptions;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_syntax::cst::{
    AnonymousClass, ArrowFunction, Block, Class, Closure, Enum, Expression, Function, Interface,
    Method, MethodBody, Program, Return, Statement, Trait, UnaryPrefix,
};
use mago_syntax::walker::Walker;
use mago_word::{Word, ascii_lowercase_word, empty_word};
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use super::{FunctionId, Inferred, Subtypes, implementations, inferred_metadata, subtypes};
use crate::analysis::{Context, with_analysis};
use crate::closure_parameters::{fits, lacks_type_arguments};
use crate::lookups::Lookups;

const ROUNDS: usize = 4;
const RETURN: &[u8] = b"return";

fn declared(function: &FunctionLikeMetadata) -> Option<&TypeMetadata> {
    return function
        .return_type_metadata
        .as_ref()
        .or(function.return_type_declaration_metadata.as_ref());
}

fn refinable(codebase: &CodebaseMetadata, function: &FunctionLikeMetadata) -> bool {
    return matches!(
        function.kind,
        FunctionLikeKind::Function | FunctionLikeKind::Method
    ) && !function.flags.has_yield()
        && declared(function).is_none_or(|declared| {
            return !declared.inferred
                && (lacks_type_arguments(codebase, &declared.type_union)
                    || vanilla_array(&declared.type_union));
        });
}

fn vanilla_array(declared: &TUnion) -> bool {
    return declared
        .types
        .iter()
        .any(|atomic| return matches!(atomic, TAtomic::Array(array) if array.is_vanilla()));
}

fn returns_values(function: &FunctionLikeMetadata, file: &File) -> bool {
    let (Ok(start), Ok(end)) = (
        usize::try_from(function.span.start.offset),
        usize::try_from(function.span.end.offset),
    ) else {
        return false;
    };
    return file.contents.get(start..end).is_some_and(|code| {
        return code
            .windows(RETURN.len())
            .any(|window| return window.eq_ignore_ascii_case(RETURN));
    });
}

#[derive(Debug)]
struct Body {
    function: FunctionId,
    values: Vec<(u32, u32)>,
    bare: bool,
    aliased: bool,
    missing: bool,
}

struct Bodies<'l, 'arena> {
    scopes: Vec<Option<Word>>,
    frames: Vec<Option<usize>>,
    found: Vec<Body>,
    lookups: Option<&'l Lookups<'l, 'arena>>,
}

impl Bodies<'_, '_> {
    fn enter(&mut self, function: Option<FunctionId>, block: Option<&Block<'_>>) {
        let Some(function) = function else {
            self.frames.push(None);
            return;
        };
        let falls_off = block.is_none_or(|block| {
            return !block.statements.last().is_some_and(|last| {
                return matches!(last, Statement::Return(_))
                    || matches!(last, Statement::Expression(statement) if matches!(statement.expression, Expression::Throw(_)));
            });
        });
        self.found.push(Body {
            function,
            values: Vec::new(),
            bare: falls_off,
            aliased: false,
            missing: false,
        });
        self.frames.push(Some(self.found.len().saturating_sub(1)));
    }

    fn scope(&self) -> Option<Word> {
        return self.scopes.last().copied().flatten();
    }

    fn alias(&mut self) {
        for position in self.frames.iter().flatten() {
            if let Some(body) = self.found.get_mut(*position) {
                body.aliased = true;
            }
        }
    }
}

struct Reader<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl Reader<'_, '_> {
    fn scoped(&self, name: &mago_syntax::cst::LocalIdentifier<'_>) -> Word {
        return ascii_lowercase_word(self.names.get(name));
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Bodies<'_, 'arena>> for Reader<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.push(Some(self.scoped(&class.name)));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.pop();
    }

    fn walk_in_interface(
        &self,
        interface: &'ast Interface<'arena>,
        bodies: &mut Bodies<'_, 'arena>,
    ) {
        bodies.scopes.push(Some(self.scoped(&interface.name)));
    }

    fn walk_out_interface(&self, _: &'ast Interface<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.push(Some(self.scoped(&used.name)));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.push(Some(self.scoped(&enumeration.name)));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        bodies: &mut Bodies<'_, 'arena>,
    ) {
        bodies.scopes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        bodies: &mut Bodies<'_, 'arena>,
    ) {
        bodies.scopes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        let block = match &method.body {
            MethodBody::Concrete(block) => Some(block),
            MethodBody::Abstract(_) => None,
        };
        let function = bodies
            .scope()
            .filter(|_| return block.is_some())
            .map(|scope| return (scope, ascii_lowercase_word(method.name.value)));
        bodies.enter(function, block);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.frames.pop();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        let name = ascii_lowercase_word(self.names.get(&function.name));
        bodies.enter(Some((empty_word(), name)), Some(&function.body));
        bodies.scopes.push(None);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.scopes.pop();
        bodies.frames.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        let captures_by_reference = closure
            .use_clause
            .iter()
            .flat_map(|clause| return clause.variables.iter())
            .any(|captured| return captured.ampersand.is_some());
        if captures_by_reference {
            bodies.alias();
        }
        bodies.enter(None, None);
    }

    fn walk_in_unary_prefix(
        &self,
        unary: &'ast UnaryPrefix<'arena>,
        bodies: &mut Bodies<'_, 'arena>,
    ) {
        if unary.operator.is_reference() {
            bodies.alias();
        }
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        bodies.frames.pop();
    }

    fn walk_in_arrow_function(
        &self,
        _: &'ast ArrowFunction<'arena>,
        bodies: &mut Bodies<'_, 'arena>,
    ) {
        bodies.enter(None, None);
    }

    fn walk_out_arrow_function(
        &self,
        _: &'ast ArrowFunction<'arena>,
        bodies: &mut Bodies<'_, 'arena>,
    ) {
        bodies.frames.pop();
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, bodies: &mut Bodies<'_, 'arena>) {
        let Some(Some(position)) = bodies.frames.last().copied() else {
            return;
        };
        let lookups = bodies.lookups;
        let Some(body) = bodies.found.get_mut(position) else {
            return;
        };
        match statement.value {
            Some(value) => {
                let span = mago_span::HasSpan::span(value);
                body.values.push((span.start.offset, span.end.offset));
                body.missing =
                    body.missing || lookups.is_some_and(|lookups| return lookups.may_miss(value));
            }
            None => body.bare = true,
        }
    }
}

fn joined(codebase: &CodebaseMetadata, types: impl IntoIterator<Item = TUnion>) -> Option<TUnion> {
    let joined = types.into_iter().reduce(|combined, next| {
        return combine_union_types(&combined, &next, codebase, CombinerOptions::default());
    })?;
    return (!joined.has_mixed() && !joined.is_mixed()).then_some(joined);
}

fn body_type(
    codebase: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
    body: &Body,
) -> Option<TUnion> {
    if body.values.is_empty() || body.aliased || body.missing {
        return None;
    }
    let mut types = Vec::with_capacity(body.values.len().saturating_add(1));
    for (start, end) in &body.values {
        types.push(
            artifacts
                .expression_types
                .get(&(*start, *end))?
                .as_ref()
                .clone(),
        );
    }
    if body.bare {
        types.push(TUnion::from_atomic(TAtomic::Null));
    }
    return joined(codebase, types);
}

fn analysed(
    context: &Context<'_>,
    file: &File,
    wanted: &BTreeSet<FunctionId>,
) -> Vec<(FunctionId, Option<TUnion>)> {
    return with_analysis(context, file, |program: &Program<'_>, names, artifacts| {
        let artifacts = artifacts.ok();
        let lookups = artifacts.map(|artifacts| return Lookups::of(program, artifacts));
        let mut bodies = Bodies {
            scopes: Vec::new(),
            frames: Vec::new(),
            found: Vec::new(),
            lookups: lookups.as_ref(),
        };
        Reader { names }.walk_program(program, &mut bodies);
        return bodies
            .found
            .iter()
            .filter(|body| return wanted.contains(&body.function))
            .map(|body| {
                let typed = artifacts
                    .and_then(|artifacts| return body_type(context.metadata, artifacts, body));
                return (body.function, typed);
            })
            .collect();
    });
}

struct Candidate {
    function: FunctionId,
    implementations: BTreeSet<FunctionId>,
}

fn candidates(
    metadata: &CodebaseMetadata,
    subtypes: &Subtypes,
    by_id: &BTreeMap<FileId, &File>,
) -> BTreeMap<FunctionId, Candidate> {
    let mut found = BTreeMap::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "the candidates are collected into an ordered map"
    )]
    for (id, function) in &metadata.function_likes {
        if !refinable(metadata, function) || !by_id.contains_key(&function.span.file_id) {
            continue;
        }
        let Some(implementations) = implementations(metadata, subtypes, *id, function) else {
            continue;
        };
        found.insert(
            *id,
            Candidate {
                function: *id,
                implementations,
            },
        );
    }
    return found;
}

struct Original {
    refinable: bool,
    declared: Option<TUnion>,
}

type Originals = BTreeMap<FunctionId, Original>;

fn originals(metadata: &CodebaseMetadata, pending: &BTreeMap<FunctionId, Candidate>) -> Originals {
    return pending
        .values()
        .flat_map(|candidate| {
            return std::iter::once(candidate.function)
                .chain(candidate.implementations.iter().copied());
        })
        .filter_map(|id| {
            let function = metadata.function_likes.get(&id)?;
            return Some((
                id,
                Original {
                    refinable: refinable(metadata, function),
                    declared: declared(function).map(|declared| return declared.type_union.clone()),
                },
            ));
        })
        .collect();
}

fn resolved(
    metadata: &CodebaseMetadata,
    originals: &Originals,
    bodies: &BTreeMap<FunctionId, Option<TUnion>>,
    candidate: &Candidate,
) -> Option<TUnion> {
    let mut types = Vec::with_capacity(candidate.implementations.len());
    for implementation in &candidate.implementations {
        let original = originals.get(implementation)?;
        let declared = original.declared.as_ref();
        if !original.refinable {
            types.push(declared?.clone());
            continue;
        }
        let returned = bodies.get(implementation)?.as_ref();
        types.push(match (returned, declared) {
            (Some(returned), Some(declared)) if !fits(metadata, returned, declared) => {
                declared.clone()
            }
            (Some(returned), _) => returned.clone(),
            (None, Some(declared)) => declared.clone(),
            (None, None) => return None,
        });
    }
    let refined = joined(metadata, types)?;
    return match &originals.get(&candidate.function)?.declared {
        Some(declared) if !fits(metadata, &refined, declared) => None,
        Some(declared) if refined == *declared => None,
        Some(_) | None => Some(refined),
    };
}

fn mentions(file: &File, names: &BTreeSet<Word>) -> bool {
    let contents: &[u8] = file.contents.as_ref();
    return names.iter().any(|name| {
        let name = name.as_bytes();
        return !name.is_empty()
            && contents
                .windows(name.len())
                .any(|window| return window.eq_ignore_ascii_case(name));
    });
}

pub(crate) fn infer_returns(
    metadata: &mut CodebaseMetadata,
    registry: &PluginRegistry,
    settings: &Settings,
    files: &[&File],
    inferred: &mut Inferred,
) {
    let by_id: BTreeMap<FileId, &File> = files
        .iter()
        .map(|file| return (file.file_id(), *file))
        .collect();
    let subtypes = subtypes(metadata);
    let pending = candidates(metadata, &subtypes, &by_id);
    let originals = originals(metadata, &pending);
    let mut wanted: BTreeMap<FileId, BTreeSet<FunctionId>> = BTreeMap::new();
    for candidate in pending.values() {
        for implementation in &candidate.implementations {
            let Some(function) = metadata.function_likes.get(implementation) else {
                continue;
            };
            let Some(file) = by_id.get(&function.span.file_id) else {
                continue;
            };
            if originals
                .get(implementation)
                .is_some_and(|original| return original.refinable)
                && returns_values(function, file)
            {
                wanted
                    .entry(function.span.file_id)
                    .or_default()
                    .insert(*implementation);
            }
        }
    }
    let mut bodies: BTreeMap<FunctionId, Option<TUnion>> = BTreeMap::new();
    let mut assigned: BTreeMap<FunctionId, TUnion> = BTreeMap::new();
    let mut reading: Vec<FileId> = wanted.keys().copied().collect();
    for _ in 0..ROUNDS {
        if reading.is_empty() {
            break;
        }
        let context = Context {
            metadata,
            registry,
            settings,
        };
        let read: Vec<(FunctionId, Option<TUnion>)> = reading
            .par_iter()
            .filter_map(|id| return Some((by_id.get(id)?, wanted.get(id)?)))
            .flat_map_iter(|(file, functions)| return analysed(&context, file, functions))
            .collect();
        bodies.extend(read);
        let typed: Vec<(FunctionId, TUnion)> = pending
            .iter()
            .filter_map(|(id, candidate)| {
                return resolved(metadata, &originals, &bodies, candidate)
                    .map(|typed| return (*id, typed));
            })
            .filter(|(id, typed)| return assigned.get(id) != Some(typed))
            .collect();
        if typed.is_empty() {
            break;
        }
        let mut named: BTreeSet<Word> = BTreeSet::new();
        for (id, typed) in typed {
            let Some(function) = metadata.function_likes.get_mut(&id) else {
                continue;
            };
            function.return_type_metadata = Some(inferred_metadata(typed.clone(), function.span));
            named.insert(id.1);
            inferred.returns.insert(id);
            assigned.insert(id, typed);
        }
        reading = wanted
            .keys()
            .filter(|id| {
                return by_id
                    .get(id)
                    .is_some_and(|file| return mentions(file, &named));
            })
            .copied()
            .collect();
    }
}
