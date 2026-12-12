use std::collections::HashMap;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::union::TUnion;
use mago_word::Word;

use super::bodies::Passed;
use crate::syntax::{CLOSURE, parameter_name, short_name};

#[derive(Debug)]
struct Taken {
    position: usize,
    name: String,
    variadic: bool,
}

impl Taken {
    fn binds(&self, passed: &Passed) -> bool {
        return match passed {
            Passed::Slot(slot) => slot.binds(self.position, &self.name, self.variadic),
            Passed::Spread => true,
        };
    }
}

#[derive(Debug)]
struct Taker {
    owner: String,
    parameters: Vec<Taken>,
}

#[derive(Debug, Default)]
pub(crate) struct Takers {
    functions: HashMap<String, Vec<Taker>>,
    methods: HashMap<String, Vec<Taker>>,
}

impl Takers {
    pub(crate) fn of(codebase: &CodebaseMetadata) -> Self {
        return codebase.function_likes.iter().fold(
            Self::default(),
            |mut takers, ((class, name), function)| {
                takers.add(*class, *name, function);
                return takers;
            },
        );
    }

    fn add(&mut self, class: Word, name: Word, function: &FunctionLikeMetadata) {
        let parameters = taken(function);
        if parameters.is_empty() {
            return;
        }
        let name = name.to_string().to_ascii_lowercase();
        let (index, key, owner) = if function.kind.is_function() {
            (&mut self.functions, short_name(&name).to_owned(), name)
        } else if !class.is_empty() && function.method_metadata.is_some() {
            (
                &mut self.methods,
                name,
                class.to_string().to_ascii_lowercase(),
            )
        } else {
            return;
        };
        index
            .entry(key)
            .or_default()
            .push(Taker { owner, parameters });
    }

    pub(crate) fn taking_function<'t>(
        &'t self,
        function: &str,
        passed: &'t Passed,
    ) -> impl Iterator<Item = &'t str> {
        return owners(&self.functions, function, passed);
    }

    pub(crate) fn taking_method<'t>(
        &'t self,
        method: &str,
        passed: &'t Passed,
    ) -> impl Iterator<Item = &'t str> {
        return owners(&self.methods, method, passed);
    }
}

fn owners<'t>(
    index: &'t HashMap<String, Vec<Taker>>,
    name: &str,
    passed: &'t Passed,
) -> impl Iterator<Item = &'t str> {
    return index
        .get(name)
        .into_iter()
        .flatten()
        .filter(|taker| {
            return taker
                .parameters
                .iter()
                .any(|taken| return taken.binds(passed));
        })
        .map(|taker| return taker.owner.as_str());
}

fn taken(function: &FunctionLikeMetadata) -> Vec<Taken> {
    return function
        .parameters
        .iter()
        .enumerate()
        .filter(|(_, parameter)| return takes_names(parameter))
        .map(|(position, parameter)| {
            return Taken {
                position,
                name: parameter_name(parameter.name.0.as_bytes()),
                variadic: parameter.flags.is_variadic(),
            };
        })
        .collect();
}

fn takes_names(parameter: &FunctionLikeParameterMetadata) -> bool {
    let native = parameter
        .type_declaration_metadata
        .as_ref()
        .map(|declared| return &declared.type_union);
    let effective = parameter
        .type_metadata
        .as_ref()
        .map(|effective| return &effective.type_union);
    if native.is_some_and(|native| return native.types.iter().all(holds_no_name)) {
        return false;
    }
    return native.is_some_and(|native| return native.types.iter().any(names))
        || effective.is_some_and(only_callables);
}

const fn holds_no_name(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Object(_) | TAtomic::Null => true,
        TAtomic::Callable(TCallable::Signature(signature)) => signature.is_closure,
        _ => false,
    };
}

const fn names(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Callable(TCallable::Signature(signature)) => !signature.is_closure,
        TAtomic::Scalar(TScalar::String(string)) => string.is_callable,
        _ => false,
    };
}

fn callable(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Callable(TCallable::Signature(_)) => true,
        TAtomic::Object(TObject::Named(named)) => named
            .name
            .as_bytes()
            .eq_ignore_ascii_case(CLOSURE.as_bytes()),
        _ => names(atomic),
    };
}

fn only_callables(union: &TUnion) -> bool {
    let mut values = union
        .types
        .iter()
        .filter(|atomic| return !atomic.is_null())
        .peekable();
    return values.peek().is_some() && values.all(callable);
}
