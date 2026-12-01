use std::collections::btree_map::Entry;
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::sync::Arc;

use mago_allocator::LocalArena;
use mago_analyzer::plugin::PluginRegistry;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::generic::TGenericParameter;
use mago_codex::ttype::combiner::CombinerOptions;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{combine_union_types, get_mixed};
use mago_database::file::{File, FileId, HasFileId};
use mago_syntax::walker::Walker;
use mago_word::{Word, empty_word, word};
use rayon::iter::{IntoParallelIterator, ParallelIterator};

use crate::analysis::{Analyses, Context};
use crate::consumers::Untyped;
use crate::index::{IndexError, load};
use crate::inferred::infer_static_literals;
use crate::narrowing::Built;
use crate::project::{Application, Project};

mod aliases;
mod bindings;
mod builder_calls;
mod container;
mod container_calls;
mod conventions;
mod evaluate;
mod fired;
mod gate;
mod hooks;
mod injection;
mod listeners;
mod members;
mod model;
mod model_registrations;
mod packages;
mod providers;
mod registrations;
mod requests;
pub(crate) mod routing;
pub(crate) mod testing;
mod units;
mod values;

pub(crate) use aliases::real_time_facade;
pub(crate) use builder_calls::DynamicWheres;
pub(crate) use conventions::{
    CALL, CONVENTIONS, ENUMERABLE, Encoding, HANDLE, Handling, INVOKE as INVOKABLE, Invokable,
    Owner, VALUE_TEMPLATE, VIA, callers as serialisation_callers, chained as serialisation_chain,
    entries as serialisation_entries, item_encoding, names_function as convention_function,
    names_member as convention_member, pipes, possible as possible_serialisers,
    words as convention_words,
};
pub(crate) use evaluate::{
    CONTAINER, DISPATCHER, EVENT_FACADE, EVENT_SERVICE_PROVIDER, returned_entries,
};
pub(crate) use fired::Dispatches;
pub(crate) use gate::{
    Abilities, AbilityName, Gate, ability_method, bound_by_actions, bound_parameter, public_method,
    resolved_ability,
};
pub(crate) use hooks::{
    Collecting as HookCollecting, Collector as HookCollector, Hooks, Listed, Made, ModelEvent,
    model_event, model_event_names,
};
pub(crate) use listeners::{
    Listened, Listeners, Observed, Sources as ListenerSources, matches_pattern,
};
pub(crate) use packages::{Mapping, Packages, Transport};

use bindings::Table;
use members::{Binding, Forwarding, Member, Members, install, key, object};
pub(crate) use members::{declared_return, named_objects};
pub(crate) use model::{Attribute, attribute as model_attribute};
use model::{ELOQUENT_BUILDER, MODEL, MODEL_TEMPLATE, Model};
pub(crate) use providers::{APP_FACADE, RegisteredProviders};
pub(crate) use registrations::{
    Base as ConfigurationBase, Certainty, Chosen, Containers, Family,
    Handling as ExceptionHandling, Inputs as RegistrationInputs, Loading, Phase, Reach, Reached,
    Registrations, Selection, Stores, mixed_in, store,
};
pub(crate) use requests::{Action, array_rule_names, rule_spellings};

pub(crate) type Forwards = BTreeMap<String, Vec<String>>;

pub(crate) struct Facts {
    pub(crate) registry: PluginRegistry,
    pub(crate) forwards: Forwards,
    pub(crate) containers: Containers,
    pub(crate) models: usize,
    pub(crate) facades: usize,
    pub(crate) untyped: Vec<Untyped>,
}

pub(crate) fn bound_to(
    metadata: &CodebaseMetadata,
    receiver: &mago_codex::ttype::atomic::object::named::TNamedObject,
    union: &TUnion,
) -> TUnion {
    return Binding::for_object(metadata, receiver.clone()).bind(metadata, union);
}

pub(crate) fn models(metadata: &CodebaseMetadata) -> Vec<String> {
    return descendants(metadata, MODEL)
        .into_iter()
        .map(|model| return model.to_string())
        .collect();
}

pub(crate) fn base_model() -> String {
    return String::from_utf8_lossy(MODEL).into_owned();
}

pub(crate) fn aliases_stub(project: &Project) -> Result<File, IndexError> {
    return aliases::stub(project);
}

pub(crate) fn registered_providers(
    project: &Project,
    application: Option<&Application>,
) -> Result<RegisteredProviders, IndexError> {
    return providers::registered(project, application);
}

pub(crate) fn descendants(metadata: &CodebaseMetadata, ancestor: &[u8]) -> Vec<Word> {
    let mut found: Vec<Word> = metadata
        .all_class_like_descendants
        .get(&key(ancestor))
        .into_iter()
        .flatten()
        .filter_map(|descendant| {
            return metadata
                .class_likes
                .get(descendant)
                .map(|class| return class.original_name);
        })
        .collect();
    found.sort();
    return found;
}

fn class_file_id(metadata: &CodebaseMetadata, class: Word) -> Option<FileId> {
    return metadata
        .class_likes
        .get(&key(class.as_bytes()))
        .map(|metadata| return metadata.span.file_id);
}

fn is_real_time(class: &str) -> bool {
    return class.starts_with(aliases::REAL_TIME_NAMESPACE);
}

struct Inputs<'s> {
    statics: Table,
    sources: Vec<&'s File>,
    vendored: Vec<File>,
}

impl Inputs<'_> {
    fn files(&self) -> impl Iterator<Item = &File> {
        return self.sources.iter().copied().chain(self.vendored.iter());
    }
}

fn inputs<'s>(
    metadata: &CodebaseMetadata,
    sources: &[&'s File],
    project: &Project,
    bootstrap: Option<&'s File>,
    registered: &'s RegisteredProviders,
) -> Result<Inputs<'s>, IndexError> {
    let mut statics = Table::default();
    for (alias, abstract_) in aliases::core_container_aliases(project)? {
        statics.aliases.insert(alias, abstract_);
    }
    statics.attributed = container::attributed(metadata);
    container::provider_pairs(metadata, registered, &mut statics);
    let source_ids: BTreeSet<FileId> = sources.iter().map(|file| return file.file_id()).collect();
    let in_sources = |class: Word| {
        return class_file_id(metadata, class).is_some_and(|id| return source_ids.contains(&id));
    };
    let facades = descendants(metadata, container::FACADE);
    for facade in &facades {
        let name = facade.to_string();
        if let Some(target) = name.strip_prefix(aliases::REAL_TIME_NAMESPACE) {
            statics
                .accessors
                .insert(name.to_ascii_lowercase(), target.to_owned());
        }
    }
    let source_names: BTreeMap<&[u8], &'s File> = sources
        .iter()
        .map(|file| return (file.name.as_ref(), *file))
        .collect();
    let facade_ids: BTreeSet<FileId> = facades
        .iter()
        .filter_map(|class| return class_file_id(metadata, *class))
        .collect();
    let mut read: Vec<&'s File> = sources
        .iter()
        .filter(|file| return facade_ids.contains(&file.file_id()))
        .copied()
        .collect();
    let mut vendored: BTreeMap<Vec<u8>, File> = BTreeMap::new();
    for file in registered.loaded() {
        match source_names.get(file.name.as_ref()) {
            Some(source) => read.push(*source),
            None => read.push(file),
        }
    }
    read.sort_by(|left, right| return left.name.cmp(&right.name));
    read.dedup_by(|left, right| return left.name == right.name);
    read.extend(bootstrap);
    for facade in facades
        .iter()
        .filter(|facade| return !in_sources(**facade) && !is_real_time(&facade.to_string()))
    {
        if let Some(path) = project.class_file(&facade.to_string()) {
            let file = load(project, &path)?;
            vendored.insert(file.name.to_vec(), file);
        }
    }
    let vendored = vendored.into_values().collect();
    return Ok(Inputs {
        statics,
        sources: read,
        vendored,
    });
}

fn collected<'f>(
    context: &Context<'_>,
    files: impl Iterator<Item = &'f File>,
    statics: &Table,
    registered: &RegisteredProviders,
    previous: &Table,
) -> (Table, Vec<container::Typed>, Vec<Untyped>) {
    let files: Vec<&File> = files.collect();
    let arena = LocalArena::new();
    let analyses = Analyses::new(context, &arena, files.iter().copied());
    let builders = container::builders(&analyses, &files, previous, registered);
    let mut table = statics.clone();
    let mut pending = Vec::new();
    let mut untyped = Vec::new();
    for file in files {
        analyses.with(file, |program, names, analysed| match analysed {
            Ok(artifacts) => {
                let mut found = container::Found::new(artifacts, file);
                container::Collector {
                    names,
                    codebase: context.metadata,
                    table: previous,
                    registered,
                    builders: &builders,
                }
                .walk_program(program, &mut found);
                pending.extend(found.record(&mut table, context.metadata));
            }
            Err(error) => untyped.push(Untyped {
                path: String::from_utf8_lossy(file.name.as_ref()).into_owned(),
                error: error.to_string(),
            }),
        });
    }
    table.seal(context.metadata);
    let mut typed: Vec<container::Typed> = pending
        .iter()
        .flat_map(|pending| return pending.typed(&table, context.metadata))
        .collect();
    typed.sort();
    typed.dedup();
    return (table, typed, untyped);
}

fn type_parameters(metadata: &mut CodebaseMetadata, typed: &[container::Typed]) {
    for parameter in typed {
        let Some(declared) = metadata
            .function_likes
            .get_mut(&(empty_word(), parameter.closure))
            .and_then(|closure| return closure.parameters.get_mut(parameter.position))
            .filter(|declared| {
                return declared.type_declaration_metadata.is_none()
                    && declared
                        .type_metadata
                        .as_ref()
                        .is_none_or(|effective| return !effective.from_docblock);
            })
        else {
            continue;
        };
        declared.type_metadata = Some(TypeMetadata::new(parameter.union.clone(), declared.span));
    }
}

fn binding_table(
    metadata: &mut CodebaseMetadata,
    settings: &Settings,
    inputs: &Inputs<'_>,
    registered: &RegisteredProviders,
) -> (Arc<Table>, Vec<Untyped>) {
    let mut table = inputs.statics.clone();
    table.seal(metadata);
    let mut table = Arc::new(table);
    let mut typed: Vec<container::Typed> = Vec::new();
    let mut rounds = 0_usize;
    loop {
        let registry = container_calls::registry(&table);
        let context = Context {
            metadata,
            registry: &registry,
            settings,
        };
        let (next, next_typed, untyped) = collected(
            &context,
            inputs.files(),
            &inputs.statics,
            registered,
            &table,
        );
        rounds = rounds.saturating_add(1);
        let bound = next
            .bindings
            .len()
            .saturating_add(next.contextual.len())
            .saturating_add(next_typed.len())
            .saturating_add(1);
        let settled = (next == *table && next_typed == typed) || rounds > bound;
        type_parameters(metadata, &next_typed);
        table = Arc::new(next);
        typed = next_typed;
        if settled {
            return (table, untyped);
        }
    }
}

fn facade_targets(metadata: &CodebaseMetadata, table: &Table) -> BTreeMap<Word, Vec<Word>> {
    let mut facades = BTreeMap::new();
    for (facade, accessor) in &table.accessors {
        if !metadata.is_instance_of(facade.as_bytes(), container::FACADE) {
            continue;
        }
        let (Some(facade), Some(targets)) = (
            metadata.class_likes.get(&key(facade.as_bytes())),
            table.classes(metadata, accessor),
        ) else {
            continue;
        };
        let targets: Option<Vec<Word>> = targets
            .iter()
            .map(|target| {
                return metadata
                    .class_likes
                    .get(&key(target.as_bytes()))
                    .map(|class| return class.original_name);
            })
            .collect();
        if let Some(targets) = targets {
            facades.insert(facade.original_name, targets);
        }
    }
    return facades;
}

fn widen_return(metadata: &CodebaseMetadata, existing: &mut Member, added: &Member) {
    let (
        Member::Method { function, .. },
        Member::Method {
            function: other, ..
        },
    ) = (existing, added)
    else {
        return;
    };
    let widened = match (declared_return(function), declared_return(other)) {
        (Some(left), Some(right)) => {
            combine_union_types(left, right, metadata, CombinerOptions::default())
        }
        _ => get_mixed(),
    };
    function.return_type_metadata = Some(TypeMetadata::new(widened, function.span));
}

fn facade_members(metadata: &CodebaseMetadata, facade: Word, targets: &[Word]) -> Members {
    let mut merged = Members::new();
    for target in targets {
        let mut members = Members::new();
        Forwarding::new(
            vec![*target],
            Binding::for_object(metadata, object(*target, None)),
        )
        .add(metadata, facade, &mut members);
        for (name, member) in members {
            match merged.entry(name) {
                Entry::Vacant(vacant) => {
                    vacant.insert(member);
                }
                Entry::Occupied(mut occupied) => {
                    widen_return(metadata, occupied.get_mut(), &member);
                }
            }
        }
    }
    return merged;
}

fn builder_forwards_to_model(metadata: &mut CodebaseMetadata) {
    let Some(builder) = metadata.class_likes.get_mut(&key(ELOQUENT_BUILDER)) else {
        return;
    };
    let Some(template) = builder.template_types.get(&word(MODEL_TEMPLATE)).cloned() else {
        return;
    };
    let parameter = TGenericParameter {
        parameter_name: word(MODEL_TEMPLATE),
        constraint: Arc::new(template.constraint),
        defining_entity: template.defining_entity,
        intersection_types: None,
    };
    let mixin = TypeMetadata::new(
        TUnion::from_atomic(TAtomic::GenericParameter(parameter)),
        builder.span,
    );
    builder.mixins.push(mixin);
}

fn model_forwards(model: &Model) -> (String, Vec<String>) {
    return (
        model.name.to_string().to_ascii_lowercase(),
        model.forwarded().iter().map(ToString::to_string).collect(),
    );
}

const SENSITIVE: [&[u8]; 6] = [
    container::FACADE,
    container::SERVICE_PROVIDER,
    injection::CONTEXTUAL_ATTRIBUTE,
    ELOQUENT_BUILDER,
    model::QUERY_BUILDER,
    model::RELATION,
];

pub(crate) fn derives_facts_from_body(metadata: &CodebaseMetadata, class: &str) -> bool {
    return SENSITIVE.iter().any(|ancestor| {
        return class.as_bytes().eq_ignore_ascii_case(ancestor)
            || metadata.is_instance_of(class.as_bytes(), ancestor);
    }) || injection::narrows(metadata, class)
        || model::evaluates_body(metadata, class);
}

pub(crate) fn reinstall_models(metadata: &mut CodebaseMetadata, classes: &[String]) -> Forwards {
    let models: Vec<Model> = classes
        .iter()
        .filter(|class| return metadata.is_instance_of(class.as_bytes(), MODEL))
        .filter_map(|class| return metadata.class_likes.get(&key(class.as_bytes())))
        .map(|class| return class.original_name)
        .collect::<Vec<Word>>()
        .into_iter()
        .map(|name| return Model::of(metadata, name))
        .collect();
    let planned: Vec<(Word, Members)> = models
        .iter()
        .map(|model| return (model.name, model.members(metadata)))
        .collect();
    for (owner, members) in planned {
        install(metadata, owner, members);
    }
    return models.iter().map(model_forwards).collect();
}

pub(crate) fn apply(
    metadata: &mut CodebaseMetadata,
    settings: &Settings,
    sources: &[&File],
    project: &Project,
    bootstrap: Option<&File>,
    registered: &RegisteredProviders,
    built: &Built,
) -> Result<Facts, IndexError> {
    let inputs = inputs(metadata, sources, project, bootstrap, registered)?;
    let read: Vec<&File> = sources
        .iter()
        .copied()
        .chain(registered.loaded())
        .chain(inputs.vendored.iter())
        .collect();
    infer_static_literals(metadata, &read);
    let (table, mut untyped) = binding_table(metadata, settings, &inputs, registered);
    untyped.extend(registered.untyped().iter().cloned());
    let facades = facade_targets(metadata, &table);
    let resolved = {
        let registry = container_calls::registry(&table);
        let context = Context {
            metadata,
            registry: &registry,
            settings,
        };
        let by_id: HashMap<FileId, &File> = sources
            .iter()
            .map(|file| return (file.file_id(), *file))
            .collect();
        injection::Resolving {
            context: &context,
            project,
            sources: &by_id,
        }
        .attributes(&table, &mut untyped)?
    };
    injection::narrow(metadata, &table, &resolved, built, sources);
    let bodies = {
        let registry = container_calls::registry(&table);
        let context = Context {
            metadata,
            registry: &registry,
            settings,
        };
        model::evaluate_bodies(&context, sources, project)?
    };
    model::install_bodies(metadata, bodies);
    let shared: &CodebaseMetadata = metadata;
    let (models, mut planned): (Vec<Model>, Vec<(Word, Members)>) = descendants(shared, MODEL)
        .into_par_iter()
        .map(|name| {
            let model = Model::of(shared, name);
            let members = model.members(shared);
            return (model, (name, members));
        })
        .unzip();
    let mut forwards: Forwards = models.iter().map(model_forwards).collect();
    forwards.extend(facades.iter().map(|(facade, targets)| {
        return (
            facade.to_string().to_ascii_lowercase(),
            targets.iter().map(ToString::to_string).collect(),
        );
    }));
    for (alias, class) in aliases::class_aliases(project)? {
        if let Some(targets) = forwards.get(&class.to_ascii_lowercase()).cloned() {
            forwards.insert(alias.to_ascii_lowercase(), targets);
        }
    }
    for (facade, targets) in &facades {
        planned.push((*facade, facade_members(metadata, *facade, targets)));
    }
    for (owner, members) in planned {
        install(metadata, owner, members);
    }
    builder_forwards_to_model(metadata);
    let builders = models
        .iter()
        .map(|model| return (key(model.name.as_bytes()), model.builder.clone()))
        .collect();
    let mut registry = container_calls::registry(&table);
    registry.register_method_provider(DynamicWheres { builders });
    return Ok(Facts {
        registry,
        forwards,
        containers: Containers::of(table),
        models: models.len(),
        facades: facades.len(),
        untyped,
    });
}
