use mago_analyzer::plugin::context::HookContext;
use mago_analyzer::plugin::hook::{FunctionCallHook, HookResult};
use mago_analyzer::plugin::provider::{Provider, ProviderMeta};
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::union::TUnion;
use mago_syntax::cst::{Argument, FunctionCall};

static META: ProviderMeta = ProviderMeta::new(
    "opcov-kept-elements",
    "Array functions that keep an element of a non-empty array",
    "array_map($callback, $array) of a non-empty array is non-empty, and array_slice($array, $offset, $length) with a literal non-negative offset and a literal length is non-empty when the array holds more elements than the slice skips",
);
const ARRAY_SLICE: &[u8] = b"array_slice";
const ARRAY_MAP: &[u8] = b"array_map";

#[derive(Debug)]
pub(crate) struct KeptElements;

impl Provider for KeptElements {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

fn minimum_size(union: &TUnion) -> Option<usize> {
    return union
        .types
        .iter()
        .map(|atomic| {
            return match atomic {
                TAtomic::Array(array) => Some(array.get_minimum_size()),
                _ => None,
            };
        })
        .try_fold(usize::MAX, |smallest, size| {
            return size.map(|size| return smallest.min(size));
        })
        .filter(|smallest| return *smallest != usize::MAX);
}

fn keeps_an_element(size: usize, offset: i64, length: Option<i64>) -> bool {
    let Ok(offset) = usize::try_from(offset) else {
        return false;
    };
    let skipped = match length {
        None => Some(offset),
        Some(0) => return false,
        Some(length) if length > 0 => Some(offset),
        Some(length) => usize::try_from(length.unsigned_abs())
            .ok()
            .and_then(|dropped| return offset.checked_add(dropped)),
    };
    return skipped.is_some_and(|skipped| return size > skipped);
}

fn non_empty(union: &TUnion) -> TUnion {
    let mut kept = union.clone();
    for atomic in kept.types.to_mut() {
        match atomic {
            TAtomic::Array(TArray::List(list)) => list.non_empty = true,
            TAtomic::Array(TArray::Keyed(keyed)) => keyed.non_empty = true,
            _ => {}
        }
    }
    return kept;
}

fn positional<'c>(
    call: &FunctionCall<'_>,
    context: &'c HookContext<'_, '_>,
) -> Option<Vec<&'c TUnion>> {
    return call
        .argument_list
        .arguments
        .iter()
        .map(|argument| {
            return match argument {
                Argument::Positional(positional) if positional.ellipsis.is_none() => {
                    context.get_expression_type(positional.value)
                }
                Argument::Positional(_) | Argument::Named(_) => None,
            };
        })
        .collect();
}

fn sliced(arguments: &[&TUnion]) -> bool {
    let (source, offset, length) = match arguments {
        [source, offset] => (*source, *offset, None),
        [source, offset, length, ..] => (*source, *offset, Some(*length)),
        _ => return false,
    };
    let (Some(size), Some(offset)) = (minimum_size(source), offset.get_single_literal_int_value())
    else {
        return false;
    };
    let length = match length {
        None => None,
        Some(length) if length.is_null() => None,
        Some(length) => match length.get_single_literal_int_value() {
            Some(length) => Some(length),
            None => return false,
        },
    };
    return keeps_an_element(size, offset, length);
}

fn mapped(arguments: &[&TUnion]) -> bool {
    let [_, array] = arguments else {
        return false;
    };
    return minimum_size(array).is_some_and(|size| return size > 0);
}

impl FunctionCallHook for KeptElements {
    fn after_function_call(
        &self,
        call: &FunctionCall<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let Some(name) = context.resolved_function() else {
            return Ok(());
        };
        let keeps: fn(&[&TUnion]) -> bool = if name.as_bytes().eq_ignore_ascii_case(ARRAY_SLICE) {
            sliced
        } else if name.as_bytes().eq_ignore_ascii_case(ARRAY_MAP) {
            mapped
        } else {
            return Ok(());
        };
        let kept = positional(call, context).is_some_and(|arguments| return keeps(&arguments));
        if !kept {
            return Ok(());
        }
        let Some(returned) = context.get_expression_type(call) else {
            return Ok(());
        };
        let typed = non_empty(returned);
        context.set_expression_type(call, typed);
        return Ok(());
    }
}
