use std::collections::{BTreeMap, HashMap};
use std::sync::Arc;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::array::keyed::TKeyedArray;
use mago_codex::ttype::atomic::array::list::TList;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{get_literal_string, get_mixed};
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Argument, ArgumentList, Call, Class, ClassLikeMemberSelector, Expression, Instantiation,
    Method, Program, Return,
};
use mago_syntax::walker::Walker;
use mago_word::{Word, word};

use super::super::evaluate::{Evaluator, Frame};
use super::super::members::{key, object, object_union};
use super::super::values::{Key, Possible, Value};
use super::super::{class_file_id, descendants};
use super::{MODEL, RELATION};
use crate::analysis::{Context, with_analysis};
use crate::eloquent::ATTRIBUTE;
use crate::index::{IndexError, load};
use crate::project::Project;

const CASTABLE: &[u8] = b"Illuminate\\Contracts\\Database\\Eloquent\\Castable";
const CASTS_METHOD: &str = "casts";
const GETTER_PARAMETER: &[u8] = b"get";
const GETTER_FACTORIES: [&[u8]; 2] = [b"make", b"get"];

pub(in crate::laravel) struct Bodies {
    returns: Vec<(Word, Word, TUnion)>,
}

fn literal(value: &Value) -> Option<TAtomic> {
    return match value {
        Value::Text(text) => get_literal_string(word(text.as_bytes()))
            .types
            .first()
            .cloned(),
        Value::Array(entries) => {
            let elements: Option<BTreeMap<usize, (bool, TUnion)>> = entries
                .iter()
                .enumerate()
                .map(|(position, (key, part))| {
                    if *key != Key::Int(i64::try_from(position).ok()?) {
                        return None;
                    }
                    return Some((position, (false, union_of(part)?)));
                })
                .collect();
            Some(TAtomic::Array(TArray::List(TList::from_known_elements(
                elements?,
            ))))
        }
        _ => None,
    };
}

fn union_of(possible: &Possible) -> Option<TUnion> {
    let atomics: Option<Vec<TAtomic>> = possible.iter().map(literal).collect();
    let atomics = atomics?;
    return (!atomics.is_empty()).then(|| return TUnion::from_vec(atomics));
}

fn table_of(possible: &Possible) -> Option<TUnion> {
    let mut tables = Vec::new();
    for value in possible.iter() {
        let Value::Array(entries) = value else {
            return None;
        };
        let mut items = BTreeMap::new();
        for (entry, cast) in entries {
            let Key::Text(name) = entry else {
                return None;
            };
            items.insert(
                ArrayKey::String(word(name.as_bytes())),
                (false, union_of(cast).unwrap_or_else(get_mixed)),
            );
        }
        let mut table = TKeyedArray::new();
        table.known_items = Some(Arc::new(items));
        tables.push(TAtomic::Array(TArray::Keyed(table)));
    }
    return (!tables.is_empty()).then(|| return TUnion::from_vec(tables));
}

fn declares(metadata: &CodebaseMetadata, class: Word, method: &str) -> bool {
    return metadata
        .get_declaring_method_class(class.as_bytes(), method.as_bytes())
        .is_some_and(|declaring| {
            return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
        });
}

fn returns_attribute(metadata: &CodebaseMetadata, class: Word, method: Word) -> bool {
    return metadata
        .get_method(class.as_bytes(), method.as_bytes())
        .and_then(|function| return function.return_type_declaration_metadata.as_ref())
        .is_some_and(|declared| {
            return declared.type_union.types.iter().any(|atomic| {
                return matches!(atomic, TAtomic::Object(TObject::Named(named)) if named.name.as_bytes().eq_ignore_ascii_case(ATTRIBUTE.as_bytes()));
            });
        })
        && metadata
            .get_method(class.as_bytes(), method.as_bytes())
            .and_then(|function| return function.return_type_metadata.as_ref())
            .is_none_or(|effective| {
                return !effective.type_union.types.iter().any(|atomic| {
                    return matches!(atomic, TAtomic::Object(TObject::Named(named)) if named.get_type_parameters().is_some_and(|parameters| return !parameters.is_empty()));
                });
            });
}

pub(in crate::laravel) fn evaluates_body(metadata: &CodebaseMetadata, class: &str) -> bool {
    let name = word(class.as_bytes());
    if !metadata.is_instance_of(class.as_bytes(), MODEL) {
        return false;
    }
    return declares(metadata, name, CASTS_METHOD) || !wanted_of(metadata, name).is_empty();
}

fn vendored_castables(
    metadata: &CodebaseMetadata,
    sources: &[&File],
    project: &Project,
) -> Result<Vec<File>, IndexError> {
    let source_ids: Vec<FileId> = sources.iter().map(|file| return file.file_id()).collect();
    let mut files = Vec::new();
    for castable in descendants(metadata, CASTABLE) {
        if class_file_id(metadata, castable).is_some_and(|id| return source_ids.contains(&id)) {
            continue;
        }
        if let Some(path) = project.class_file(&castable.to_string()) {
            files.push(load(project, &path)?);
        }
    }
    return Ok(files);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Need {
    Getter,
    Relation,
}

struct Wanted {
    class: String,
    method: String,
    model: Word,
    function: Word,
    need: Need,
}

fn getter_argument<'a, 'arena>(
    arguments: &'a ArgumentList<'arena>,
) -> Option<&'a Expression<'arena>> {
    let named = arguments.arguments.iter().find_map(|argument| {
        return match argument {
            Argument::Named(named) if named.name.value == GETTER_PARAMETER => Some(named.value),
            Argument::Named(_) | Argument::Positional(_) => None,
        };
    });
    return named.or_else(|| {
        return match arguments.arguments.first()? {
            Argument::Positional(positional) => Some(positional.value),
            Argument::Named(_) => None,
        };
    });
}

#[derive(Default)]
struct Spans {
    getters: Vec<Span>,
    returns: Vec<Span>,
}

struct BodyWalker;

impl<'ast, 'arena> Walker<'ast, 'arena, Spans> for BodyWalker {
    fn walk_in_call(&self, call: &'ast Call<'arena>, spans: &mut Spans) {
        let Call::StaticMethod(call) = call else {
            return;
        };
        let ClassLikeMemberSelector::Identifier(selector) = &call.method else {
            return;
        };
        if !GETTER_FACTORIES
            .iter()
            .any(|factory| return selector.value.eq_ignore_ascii_case(factory))
        {
            return;
        }
        if let Some(getter) = getter_argument(&call.argument_list) {
            spans.getters.push(getter.span());
        }
    }

    fn walk_in_instantiation(&self, new: &'ast Instantiation<'arena>, spans: &mut Spans) {
        if let Some(getter) = new.argument_list.as_ref().and_then(getter_argument) {
            spans.getters.push(getter.span());
        }
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, spans: &mut Spans) {
        if let Some(value) = statement.value {
            spans.returns.push(value.span());
        }
    }
}

struct Located<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

#[derive(Default)]
struct Bodied {
    class: Option<String>,
    methods: BTreeMap<(String, String), Spans>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Bodied> for Located<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, bodied: &mut Bodied) {
        bodied.class = Some(
            String::from_utf8_lossy(self.names.resolve(&class.name).unwrap_or(class.name.value))
                .to_ascii_lowercase(),
        );
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, bodied: &mut Bodied) {
        bodied.class = None;
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, bodied: &mut Bodied) {
        let Some(class) = bodied.class.clone() else {
            return;
        };
        let mut spans = Spans::default();
        BodyWalker.walk_method(method, &mut spans);
        bodied.methods.insert(
            (
                class,
                String::from_utf8_lossy(method.name.value).to_ascii_lowercase(),
            ),
            spans,
        );
    }
}

fn signature_returns(getter: &TUnion) -> Option<Vec<TAtomic>> {
    let mut returned = Vec::new();
    for atomic in getter.types.iter() {
        let TAtomic::Callable(TCallable::Signature(signature)) = atomic else {
            return None;
        };
        returned.extend(signature.return_type.as_deref()?.types.iter().cloned());
    }
    return Some(returned);
}

fn relation_returns(metadata: &CodebaseMetadata, returned: &TUnion) -> Vec<TAtomic> {
    return returned
        .types
        .iter()
        .filter(|atomic| {
            return matches!(atomic, TAtomic::Object(TObject::Named(named))
                if metadata.is_instance_of(named.name.as_bytes(), RELATION)
                    && named.get_type_parameters().is_some_and(|parameters| return !parameters.is_empty()));
        })
        .cloned()
        .collect();
}

fn typed_bodies(
    context: &Context<'_>,
    file: &File,
    wanted: &[Wanted],
) -> Vec<(Word, Word, TUnion)> {
    let metadata = context.metadata;
    return with_analysis(context, file, |program: &Program<'_>, names, analysed| {
        let Ok(artifacts) = analysed else {
            return Vec::new();
        };
        let mut bodied = Bodied::default();
        Located { names }.walk_program(program, &mut bodied);
        let mut typed = Vec::new();
        for want in wanted {
            let Some(spans) = bodied.methods.get(&(
                want.class.to_ascii_lowercase(),
                want.method.to_ascii_lowercase(),
            )) else {
                continue;
            };
            let mut atomics: Vec<TAtomic> = Vec::new();
            let mut known = true;
            let found = match want.need {
                Need::Getter => &spans.getters,
                Need::Relation => &spans.returns,
            };
            for span in found {
                let Some(union) = artifacts.get_expression_type(span) else {
                    known = false;
                    continue;
                };
                match want.need {
                    Need::Getter => match signature_returns(union) {
                        Some(returned) => atomics.extend(returned),
                        None => known = false,
                    },
                    Need::Relation => atomics.extend(relation_returns(metadata, union)),
                }
            }
            if !known || atomics.is_empty() {
                continue;
            }
            let union = TUnion::from_vec(atomics);
            let returned = match want.need {
                Need::Getter => object_union(object(word(ATTRIBUTE.as_bytes()), Some(vec![union]))),
                Need::Relation => union,
            };
            typed.push((want.model, want.function, returned));
        }
        return typed;
    });
}

fn needs(metadata: &CodebaseMetadata, model: Word, method: Word) -> Option<Need> {
    if !declares(metadata, model, &method.to_string()) {
        return None;
    }
    if returns_attribute(metadata, model, method) {
        return Some(Need::Getter);
    }
    let function = metadata.get_method(model.as_bytes(), method.as_bytes())?;
    let returned = function.return_type_metadata.as_ref();
    let untyped_relation = returned.is_none_or(|returned| {
        return returned.type_union.types.iter().any(|atomic| {
            return matches!(atomic, TAtomic::Object(TObject::Named(named))
                if metadata.is_instance_of(named.name.as_bytes(), RELATION)
                    && named.get_type_parameters().is_none_or(<[TUnion]>::is_empty));
        });
    });
    let required = function
        .parameters
        .iter()
        .any(|parameter| return !parameter.flags.has_default() && !parameter.flags.is_variadic());
    return (untyped_relation && !required).then_some(Need::Relation);
}

fn wanted_of(metadata: &CodebaseMetadata, model: Word) -> Vec<Wanted> {
    let Some(found) = metadata.get_class_like(model.as_bytes()) else {
        return Vec::new();
    };
    let mut methods: Vec<Word> = found.methods.iter().copied().collect();
    methods.sort();
    return methods
        .into_iter()
        .filter_map(|method| {
            let need = needs(metadata, model, method)?;
            let function = metadata.get_method(model.as_bytes(), method.as_bytes())?;
            return Some(Wanted {
                class: found.original_name.to_string(),
                method: function.original_name.to_string(),
                model,
                function: method,
                need,
            });
        })
        .collect();
}

pub(in crate::laravel) fn evaluate(
    context: &Context<'_>,
    sources: &[&File],
    project: &Project,
) -> Result<Bodies, IndexError> {
    let metadata = context.metadata;
    let vendored = vendored_castables(metadata, sources, project)?;
    let files: HashMap<FileId, &File> = sources
        .iter()
        .copied()
        .chain(vendored.iter())
        .map(|file| return (file.file_id(), file))
        .collect();
    let evaluator = Evaluator::new(context, &files);
    let mut returns = Vec::new();
    let mut by_file: BTreeMap<FileId, Vec<Wanted>> = BTreeMap::new();
    for model in descendants(metadata, MODEL) {
        let class = model.to_string();
        if declares(metadata, model, CASTS_METHOD)
            && let Some(table) = evaluator
                .call(&class, CASTS_METHOD, Frame::of(Some(&class)))
                .as_ref()
                .and_then(table_of)
        {
            returns.push((model, word(CASTS_METHOD.as_bytes()), table));
        }
        if let Some(id) = class_file_id(metadata, model).filter(|id| return files.contains_key(id))
        {
            by_file
                .entry(id)
                .or_default()
                .extend(wanted_of(metadata, model));
        }
    }
    for (id, wanted) in &by_file {
        if wanted.is_empty() {
            continue;
        }
        if let Some(file) = files.get(id) {
            returns.extend(typed_bodies(context, file, wanted));
        }
    }
    return Ok(Bodies { returns });
}

pub(in crate::laravel) fn install(metadata: &mut CodebaseMetadata, bodies: Bodies) {
    for (class, method, returned) in bodies.returns {
        if let Some(function) = metadata
            .function_likes
            .get_mut(&(key(class.as_bytes()), key(method.as_bytes())))
        {
            function.return_type_metadata = Some(TypeMetadata::new(returned, function.span));
        }
    }
}
