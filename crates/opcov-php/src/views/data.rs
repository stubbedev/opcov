use std::collections::{BTreeMap, BTreeSet};

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArgumentList, Call, ClassLikeMemberSelector, Expression, FunctionCall, MethodCall,
    StaticMethodCall,
};
use mago_syntax::walker::Walker;
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use super::template::docblock_type;
use crate::analysis::{Context, with_analysis};
use crate::syntax::{argument_value, string_literal};

const VIEW_FUNCTION: &[u8] = b"view";
const VIEW_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\View";
const RESPONSE_FUNCTION: &[u8] = b"response";
const MAKE: &[u8] = b"make";
const VIEW_METHOD: &[u8] = b"view";
const NEEDLES: [&[u8]; 2] = [b"view(", b"View::make("];

#[derive(Debug, Clone, PartialEq, Eq)]
enum Typing {
    Classes(BTreeSet<String>),
    Unknown,
}

impl Typing {
    fn join(&mut self, other: Self) {
        match (self, other) {
            (Self::Classes(known), Self::Classes(more)) => known.extend(more),
            (slot, Self::Unknown) => *slot = Self::Unknown,
            (Self::Unknown, Self::Classes(_)) => {}
        }
    }
}

type Variables = BTreeMap<String, Typing>;

fn merge(into: &mut Variables, from: Variables) {
    for (variable, typing) in from {
        match into.get_mut(&variable) {
            Some(known) => known.join(typing),
            None => {
                into.insert(variable, typing);
            }
        }
    }
}

#[derive(Debug, Default)]
pub(crate) struct ViewData(BTreeMap<String, Variables>);

impl ViewData {
    pub(crate) fn variables(&self, names: &[String]) -> BTreeMap<String, BTreeSet<String>> {
        let mut merged: Variables = BTreeMap::new();
        for name in names {
            if let Some(variables) = self.0.get(name) {
                merge(&mut merged, variables.clone());
            }
        }
        return merged
            .into_iter()
            .filter_map(|(variable, typing)| {
                return match typing {
                    Typing::Classes(classes) => Some((variable, classes)),
                    Typing::Unknown => None,
                };
            })
            .collect();
    }
}

struct Rendered<'r, 'arena> {
    names: &'r ResolvedNames<'arena>,
}

type Sites = Vec<(String, Span)>;

fn first_two<'a, 'arena>(
    list: &'a ArgumentList<'arena>,
) -> Option<(&'a Expression<'arena>, &'a Expression<'arena>)> {
    let mut arguments = list.arguments.iter().map(argument_value);
    return Some((arguments.next()?, arguments.next()?));
}

impl Rendered<'_, '_> {
    fn record(list: &ArgumentList<'_>, found: &mut Sites) {
        let Some((view, data)) = first_two(list) else {
            return;
        };
        if let Some(view) = string_literal(view.unparenthesized()) {
            found.push((view.replace('/', "."), data.span()));
        }
    }

    fn is_response(&self, object: &Expression<'_>) -> bool {
        let Expression::Call(Call::Function(call)) = object.unparenthesized() else {
            return false;
        };
        let Expression::Identifier(function) = call.function else {
            return false;
        };
        return self
            .names
            .get(function)
            .eq_ignore_ascii_case(RESPONSE_FUNCTION)
            || function.value().eq_ignore_ascii_case(RESPONSE_FUNCTION);
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Sites> for Rendered<'_, 'arena> {
    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, found: &mut Sites) {
        let Expression::Identifier(function) = call.function else {
            return;
        };
        if self.names.get(function).eq_ignore_ascii_case(VIEW_FUNCTION)
            || function.value().eq_ignore_ascii_case(VIEW_FUNCTION)
        {
            Self::record(&call.argument_list, found);
        }
    }

    fn walk_in_static_method_call(&self, call: &'ast StaticMethodCall<'arena>, found: &mut Sites) {
        let (Expression::Identifier(class), ClassLikeMemberSelector::Identifier(method)) =
            (call.class, &call.method)
        else {
            return;
        };
        if self.names.get(class).eq_ignore_ascii_case(VIEW_FACADE)
            && method.value.eq_ignore_ascii_case(MAKE)
        {
            Self::record(&call.argument_list, found);
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, found: &mut Sites) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        if method.value.eq_ignore_ascii_case(VIEW_METHOD) && self.is_response(call.object) {
            Self::record(&call.argument_list, found);
        }
    }
}

fn typed(artifacts: &AnalysisArtifacts, sites: Sites) -> BTreeMap<String, Variables> {
    let mut found: BTreeMap<String, Variables> = BTreeMap::new();
    for (view, span) in sites {
        let Some(union) = artifacts.get_expression_type(&span) else {
            continue;
        };
        let variables = found.entry(view).or_default();
        for atomic in union.types.iter() {
            let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
                continue;
            };
            for (key, (_, value)) in keyed
                .known_items
                .iter()
                .flat_map(|items| return items.iter())
            {
                let ArrayKey::String(key) = key else {
                    continue;
                };
                let typing = docblock_type(value).map_or(Typing::Unknown, |typed| {
                    return Typing::Classes(BTreeSet::from([typed]));
                });
                merge(variables, BTreeMap::from([(key.to_string(), typing)]));
            }
        }
    }
    return found;
}

fn mentions_view(contents: &[u8]) -> bool {
    return NEEDLES.iter().any(|needle| {
        return contents
            .windows(needle.len())
            .any(|window| return window.eq_ignore_ascii_case(needle));
    });
}

pub(crate) fn collect(context: &Context<'_>, files: &[&File]) -> ViewData {
    let found: Vec<BTreeMap<String, Variables>> = files
        .par_iter()
        .filter(|file| return mentions_view(file.contents.as_ref()))
        .map(|file| {
            return with_analysis(context, file, |program, names, analysed| {
                let mut sites = Sites::new();
                Rendered { names }.walk_program(program, &mut sites);
                return analysed.map_or_else(
                    |_| return BTreeMap::new(),
                    |artifacts| return typed(artifacts, sites),
                );
            });
        })
        .collect();
    let mut data: BTreeMap<String, Variables> = BTreeMap::new();
    for file in found {
        for (view, variables) in file {
            merge(data.entry(view).or_default(), variables);
        }
    }
    return ViewData(data);
}
