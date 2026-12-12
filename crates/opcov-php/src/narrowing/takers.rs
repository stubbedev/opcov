use std::collections::HashMap;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::union::TUnion;

use super::bodies::{Handed, Passed};
use super::scope::CLOSURE;
use crate::syntax::parameter_name;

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
    class: String,
    parameters: Vec<Taken>,
}

#[derive(Debug, Default)]
pub(crate) struct Takers {
    methods: HashMap<String, Vec<Taker>>,
}

impl Takers {
    pub(crate) fn of(codebase: &CodebaseMetadata) -> Self {
        let methods = codebase
            .function_likes
            .iter()
            .filter(|((class, _), function)| {
                return !class.is_empty() && function.method_metadata.is_some();
            })
            .filter_map(|((class, method), function)| {
                let parameters: Vec<Taken> = function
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
                return (!parameters.is_empty()).then(|| {
                    return (
                        method.to_string().to_ascii_lowercase(),
                        Taker {
                            class: class.to_string().to_ascii_lowercase(),
                            parameters,
                        },
                    );
                });
            })
            .fold(
                HashMap::<String, Vec<Taker>>::new(),
                |mut methods, (method, taker)| {
                    methods.entry(method).or_default().push(taker);
                    return methods;
                },
            );
        return Self { methods };
    }

    pub(crate) fn taking<'t>(&'t self, handed: &'t Handed) -> impl Iterator<Item = &'t str> {
        return self
            .methods
            .get(&handed.method)
            .into_iter()
            .flatten()
            .filter(|taker| {
                return taker
                    .parameters
                    .iter()
                    .any(|taken| return taken.binds(&handed.passed));
            })
            .map(|taker| return taker.class.as_str());
    }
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
        TAtomic::Object(TObject::Named(named)) => {
            named.name.as_bytes().eq_ignore_ascii_case(CLOSURE)
        }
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
