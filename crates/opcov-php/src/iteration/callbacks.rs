use std::collections::BTreeSet;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;
use mago_span::HasSpan;
use mago_syntax::cst::{Argument, Closure, Expression, FunctionLikeParameter, MethodCall};
use mago_word::Word;

use super::returns::{Prover, Reached, Ungrouped, Why, member, one_of};
use super::{Iteration, Unproven, bare};
use crate::eloquent;
use crate::laravel::{bound_to, collection_of};
use crate::syntax::{Slot, argument_value};
use crate::types::union_of;

pub(super) const CHUNKING: [&[u8]; 4] = [
    b"chunk",
    b"chunkById",
    b"chunkByIdDesc",
    b"orderedChunkById",
];
const CHUNKERS: [&[u8]; 3] = [
    b"Illuminate\\Database\\Concerns\\BuildsQueries",
    b"Illuminate\\Database\\Eloquent\\Relations\\BelongsToMany",
    b"Illuminate\\Database\\Eloquent\\Relations\\HasOneOrManyThrough",
];
pub(super) const RELATION: &[u8] = b"Illuminate\\Database\\Eloquent\\Relations\\Relation";
const FORWARDING: &[u8] = b"__call";
const CALLBACK_POSITION: usize = 1;
const CALLBACK_NAME: &str = "callback";
const ROWS_POSITION: usize = 1;
const ELOQUENT_BUILDER: &[u8] = b"Illuminate\\Database\\Eloquent\\Builder";
const QUERY_BUILDER: &[u8] = b"Illuminate\\Database\\Query\\Builder";
const SUPPORT_COLLECTION: &[u8] = b"Illuminate\\Support\\Collection";

#[derive(Debug, Clone, Copy)]
pub(super) struct Chunking<'ast, 'arena> {
    call: &'ast MethodCall<'arena>,
    name: &'arena [u8],
    closure: &'ast Closure<'arena>,
    class: Option<Word>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Refusal {
    Shadowed,
    Other,
}

fn declares_chunking(metadata: &CodebaseMetadata, class: &[u8], method: &[u8]) -> bool {
    return metadata
        .get_declaring_method_class(class, method)
        .is_some_and(|declaring| return one_of(declaring.as_bytes(), &CHUNKERS));
}

fn forwarded(metadata: &CodebaseMetadata, relation: &TNamedObject) -> Option<TNamedObject> {
    let declared = metadata.get_class_like(RELATION)?;
    let [mixin] = declared.mixins.as_slice() else {
        return None;
    };
    let bound = bound_to(metadata, relation, &mixin.type_union);
    let [TAtomic::Object(TObject::Named(builder))] = bound.types.as_ref() else {
        return None;
    };
    return Some(builder.clone());
}

fn receiving(
    metadata: &CodebaseMetadata,
    atomic: &TAtomic,
    method: &[u8],
    shadowed: &BTreeSet<Vec<u8>>,
) -> Result<TNamedObject, Refusal> {
    let TAtomic::Object(TObject::Named(named)) = atomic else {
        return Err(Refusal::Other);
    };
    let class = named.name.as_bytes();
    if declares_chunking(metadata, class, method) {
        return Ok(named.clone());
    }
    let forwards = metadata.is_instance_of(class, RELATION)
        && metadata.get_declaring_method_class(class, method).is_none()
        && metadata
            .get_declaring_method_class(class, FORWARDING)
            .is_some_and(|declaring| return declaring.as_bytes().eq_ignore_ascii_case(RELATION));
    if !forwards {
        return Err(Refusal::Other);
    }
    if shadowed.contains(&method.to_ascii_lowercase()) {
        return Err(Refusal::Shadowed);
    }
    return forwarded(metadata, named)
        .filter(|builder| return declares_chunking(metadata, builder.name.as_bytes(), method))
        .ok_or(Refusal::Other);
}

fn parameter_type(closure: &TUnion) -> Option<&TUnion> {
    let [TAtomic::Callable(TCallable::Signature(signature))] = closure.types.as_ref() else {
        return None;
    };
    return signature.get_parameters().first()?.get_type_signature();
}

fn promised(metadata: &CodebaseMetadata, builder: &TNamedObject, method: &[u8]) -> Option<TUnion> {
    let declared = metadata.get_declaring_method(builder.name.as_bytes(), method)?;
    let callback = declared
        .parameters
        .get(CALLBACK_POSITION)?
        .type_metadata
        .as_ref()?;
    return Some(bound_to(
        metadata,
        builder,
        parameter_type(&callback.type_union)?,
    ));
}

fn upper_bounds(atomic: &TAtomic, into: &mut Vec<TAtomic>) {
    match atomic {
        TAtomic::GenericParameter(parameter) => {
            for bound in parameter.constraint.types.iter() {
                upper_bounds(bound, into);
            }
        }
        _ => into.push(atomic.clone()),
    }
}

fn rows_of(chunks: &[TUnion]) -> Option<TUnion> {
    let mut rows = Vec::new();
    for chunk in chunks {
        let [TAtomic::Object(TObject::Named(collection))] = chunk.types.as_ref() else {
            return None;
        };
        let row = collection.get_type_parameters()?.get(ROWS_POSITION)?;
        if row.is_mixed() {
            return None;
        }
        for atomic in row.types.iter() {
            upper_bounds(atomic, &mut rows);
        }
    }
    return union_of(rows);
}

fn collections(
    metadata: &CodebaseMetadata,
    builders: &[TNamedObject],
    rows: Option<&TUnion>,
) -> Option<Vec<Word>> {
    let eloquent = |builder: &TNamedObject| {
        return metadata.is_instance_of(builder.name.as_bytes(), ELOQUENT_BUILDER);
    };
    if builders.iter().all(|builder| {
        return !eloquent(builder)
            && metadata.is_instance_of(builder.name.as_bytes(), QUERY_BUILDER);
    }) {
        return Some(vec![mago_word::word(SUPPORT_COLLECTION)]);
    }
    if !builders.iter().all(eloquent) {
        return None;
    }
    let mut collected = Vec::new();
    for atomic in rows?.types.iter() {
        let TAtomic::Object(TObject::Named(model)) = atomic else {
            return None;
        };
        let class = metadata.get_class_like(model.name.as_bytes())?;
        if !metadata.is_instance_of(model.name.as_bytes(), eloquent::MODEL.as_bytes()) {
            return None;
        }
        collected.push(collection_of(metadata, class.original_name));
        let mut descendants: Vec<Word> = metadata
            .all_class_like_descendants
            .get(&class.name)
            .into_iter()
            .flatten()
            .filter_map(|descendant| return metadata.class_likes.get(descendant))
            .map(|descendant| return descendant.original_name)
            .collect();
        descendants.sort();
        collected.extend(
            descendants
                .into_iter()
                .map(|descendant| return collection_of(metadata, descendant)),
        );
    }
    return Some(collected);
}

const fn by_value(parameter: &FunctionLikeParameter<'_>) -> bool {
    return parameter.ampersand.is_none() && parameter.ellipsis.is_none();
}

impl<'ast, 'arena> Chunking<'ast, 'arena> {
    pub(super) fn of(call: &'ast MethodCall<'arena>, class: Option<Word>) -> Option<Self> {
        let name = member(&call.method)?;
        if !one_of(name, &CHUNKING) {
            return None;
        }
        let mut callback = None;
        for (position, argument) in call.argument_list.arguments.iter().enumerate() {
            if matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some())
            {
                return None;
            }
            if Slot::of(position, argument).binds(CALLBACK_POSITION, CALLBACK_NAME, false) {
                callback = Some(argument_value(argument));
            }
        }
        let Expression::Closure(closure) = bare(callback?) else {
            return None;
        };
        return Some(Self {
            call,
            name,
            closure,
            class,
        });
    }

    pub(super) const fn class(&self) -> Option<Word> {
        return self.class;
    }

    pub(super) fn offset(&self) -> u32 {
        return self.closure.span().start.offset;
    }

    fn builders(
        &self,
        metadata: &CodebaseMetadata,
        receiver: &TUnion,
        shadowed: &BTreeSet<Vec<u8>>,
    ) -> Result<Vec<TNamedObject>, Refusal> {
        if receiver.types.is_empty() {
            return Err(Refusal::Other);
        }
        return receiver
            .types
            .iter()
            .map(|atomic| return receiving(metadata, atomic, self.name, shadowed))
            .collect();
    }

    pub(super) fn iteration(
        &self,
        mut prover: Prover<'_, 'arena>,
        shadowed: &BTreeSet<Vec<u8>>,
        target: u32,
        r#type: Option<&str>,
    ) -> Iteration {
        let unproven = |reason| {
            return Iteration::MaybeEmpty {
                r#type: r#type.map(str::to_owned),
                unproven: reason,
            };
        };
        let receiver = prover.artifacts.get_expression_type(self.call.object);
        let written = String::from_utf8_lossy(self.name);
        let method = receiver.map_or_else(
            || return written.to_string(),
            |receiver| return format!("{}::{written}", receiver.get_id()),
        );
        let builders = match receiver.map(|receiver| {
            return self.builders(prover.metadata, receiver, shadowed);
        }) {
            Some(Ok(builders)) => builders,
            Some(Err(Refusal::Shadowed)) => {
                return unproven(Some(Unproven::ChunkMacro { method }));
            }
            Some(Err(Refusal::Other)) | None => {
                return unproven(Some(Unproven::ChunkReceiver { method }));
            }
        };
        let Some(parameter) = self.closure.parameter_list.parameters.first() else {
            return unproven(None);
        };
        let variable = String::from_utf8_lossy(parameter.variable.name).into_owned();
        let chunks: Option<Vec<TUnion>> = builders
            .iter()
            .map(|builder| return promised(prover.metadata, builder, self.name))
            .collect();
        let bounds = if parameter.hint.is_some() {
            prover
                .artifacts
                .get_expression_type(self.closure)
                .and_then(parameter_type)
                .map(|bound| return vec![bound.clone()])
        } else {
            chunks.clone()
        };
        let rows = chunks.as_deref().and_then(rows_of);
        let exact = collections(prover.metadata, &builders, rows.as_ref());
        let trusted = by_value(parameter)
            && exact.as_ref().map_or_else(
                || {
                    return bounds.is_some_and(|bounds| {
                        return bounds.iter().all(|bound| return prover.trusted(bound));
                    });
                },
                |exact| {
                    return exact
                        .iter()
                        .all(|class| return prover.trusted_class(class.as_bytes()));
                },
            );
        if !trusted {
            return unproven(Some(Unproven::ChunkParameter {
                method,
                parameter: variable,
            }));
        }
        let chunk = prover.chunk(self.call.object, exact.unwrap_or_default());
        return match prover.callback(self.closure, parameter.variable.name, rows, chunk, target) {
            Reached::NonEmpty(_) => Iteration::Chunked { method },
            Reached::Entered(Some(_) | None) | Reached::MaybeEmpty(None) => {
                unproven(Some(Unproven::ChunkKept {
                    method,
                    parameter: variable,
                }))
            }
            Reached::MaybeEmpty(Some(Why::Ungrouped(Ungrouped::Rows { key }))) => {
                unproven(Some(Unproven::ChunkRows { method, key }))
            }
            Reached::MaybeEmpty(Some(Why::Ungrouped(Ungrouped::Attribute { model, key }))) => {
                unproven(Some(Unproven::ChunkAttribute { method, model, key }))
            }
            Reached::MaybeEmpty(Some(Why::Keys(gap))) => {
                unproven(Some(Unproven::ChunkKeys { method, gap }))
            }
            Reached::Unfollowed => unproven(Some(Unproven::ChunkUnfollowed { method })),
        };
    }
}
