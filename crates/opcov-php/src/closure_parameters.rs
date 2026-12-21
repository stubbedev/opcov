use std::cell::RefCell;
use std::collections::HashMap;
use std::hash::BuildHasher;
use std::rc::Rc;

use mago_analyzer::plugin::context::HookContext;
use mago_analyzer::plugin::hook::{ExpressionHook, ExpressionHookResult, HookResult};
use mago_analyzer::plugin::provider::{Provider, ProviderMeta};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::{FunctionLikeKind, FunctionLikeMetadata};
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::comparator::ComparisonResult;
use mago_codex::ttype::comparator::union_comparator::is_contained_by;
use mago_codex::ttype::union::TUnion;
use mago_span::Span;
use mago_syntax::cst::Expression;
use mago_word::Word;

use crate::stubs::promises;
use crate::types::union_of;

static META: ProviderMeta = ProviderMeta::new(
    "opcov-closure-parameters",
    "Type arguments and promises of closure parameters hinted with a class",
    "A closure parameter hinted with a generic class and no type arguments takes the narrower type the callable it is passed as promises, such as the Collection<int, TValue> a builder's chunk passes its callback; a parameter hinted with any class also takes the opcov stub interfaces that type carries, such as NonEmptyCollection",
);

struct Promise {
    name: Word,
    narrower: TUnion,
    entered: Option<Rc<TUnion>>,
}

type Promised = Vec<Promise>;

#[derive(Debug)]
pub(crate) struct ClosureParameters;

thread_local! {
    static PENDING: RefCell<HashMap<Span, Promised>> = RefCell::new(HashMap::new());
}

fn bare_generic(codebase: &CodebaseMetadata, parameter: &FunctionLikeParameterMetadata) -> bool {
    return parameter
        .get_type_metadata()
        .is_some_and(|declared| return lacks_type_arguments(codebase, &declared.type_union));
}

pub(crate) fn fits(codebase: &CodebaseMetadata, narrower: &TUnion, declared: &TUnion) -> bool {
    return is_contained_by(
        codebase,
        narrower,
        declared,
        false,
        false,
        false,
        &mut ComparisonResult::default(),
    );
}

pub(crate) fn lacks_type_arguments(codebase: &CodebaseMetadata, declared: &TUnion) -> bool {
    return declared.types.iter().any(|atomic| {
        let TAtomic::Object(TObject::Named(named)) = atomic else {
            return false;
        };
        return named.get_type_parameters().is_none()
            && codebase
                .get_class_like(named.name.as_bytes())
                .is_some_and(|class| return !class.template_types.is_empty());
    });
}

fn declares_object(parameter: &FunctionLikeParameterMetadata) -> bool {
    return parameter.get_type_metadata().is_some_and(|declared| {
        return declared
            .type_union
            .types
            .iter()
            .any(|atomic| return matches!(atomic, TAtomic::Object(TObject::Named(_))));
    });
}

fn refinable(function: &FunctionLikeMetadata) -> bool {
    return matches!(
        function.kind,
        FunctionLikeKind::Closure | FunctionLikeKind::ArrowFunction
    ) && function.parameters.iter().any(declares_object);
}

fn with_promises(
    codebase: &CodebaseMetadata,
    declared: &TUnion,
    narrower: &TUnion,
) -> Option<TUnion> {
    let promised: Vec<&TNamedObject> = narrower
        .types
        .iter()
        .filter_map(|atomic| {
            return match atomic {
                TAtomic::Object(TObject::Named(named)) => Some(named),
                _ => None,
            };
        })
        .flat_map(|named| return promises(codebase, named))
        .collect();
    if promised.is_empty() {
        return None;
    }
    let mut changed = false;
    let types: Vec<TAtomic> = declared
        .types
        .iter()
        .map(|atomic| {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                return atomic.clone();
            };
            if !codebase.is_inheritable(named.name.as_bytes()) {
                return atomic.clone();
            }
            let mut joined = atomic.clone();
            for promise in &promised {
                let already = named.get_intersection_types().is_some_and(|present| {
                    return present.iter().any(|present| {
                        return matches!(present, TAtomic::Object(TObject::Named(present)) if present.name == promise.name);
                    });
                });
                if !already {
                    joined.add_intersection_type(TAtomic::Object(TObject::Named((*promise).clone())));
                    changed = true;
                }
            }
            return joined;
        })
        .collect();
    if !changed {
        return None;
    }
    return union_of(types);
}

fn promised<S: BuildHasher>(
    codebase: &CodebaseMetadata,
    function: &FunctionLikeMetadata,
    inferred: &HashMap<usize, TUnion, S>,
) -> Promised {
    return function
        .parameters
        .iter()
        .enumerate()
        .filter(|(_, parameter)| {
            return !parameter.flags.is_by_reference() && declares_object(parameter);
        })
        .filter_map(|(position, parameter)| {
            let narrower = inferred.get(&position)?;
            let declared = &parameter.get_type_metadata()?.type_union;
            if narrower.is_mixed() || narrower.is_nullable() {
                return None;
            }
            let refined = if bare_generic(codebase, parameter) && fits(codebase, narrower, declared)
            {
                narrower.clone()
            } else {
                with_promises(codebase, declared, narrower)?
            };
            return Some(Promise {
                name: parameter.get_name().0,
                narrower: refined,
                entered: None,
            });
        })
        .collect();
}

fn take(span: Span) {
    PENDING.with_borrow_mut(|pending| return pending.remove(&span));
}

fn hold(span: Span, promised: Promised) {
    PENDING.with_borrow_mut(|pending| {
        pending.insert(span, promised);
    });
}

fn keep(span: Span, context: &mut HookContext<'_, '_>) {
    PENDING.with_borrow_mut(|pending| {
        let Some(promised) = pending.get_mut(&span) else {
            return;
        };
        for promise in promised {
            let Some(current) = context.block_context().locals.get(&promise.name).cloned() else {
                continue;
            };
            let entering = promise
                .entered
                .as_ref()
                .is_none_or(|entered| return Rc::ptr_eq(entered, &current));
            if !entering {
                continue;
            }
            promise.entered = Some(current);
            context.set_variable_type(promise.name.as_bytes(), promise.narrower.clone());
        }
    });
}

impl Provider for ClosureParameters {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

impl ExpressionHook for ClosureParameters {
    fn before_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<ExpressionHookResult> {
        let codebase = context.codebase();
        if let Some(function) = context.get_closure_metadata(expression) {
            if !refinable(function) {
                return Ok(ExpressionHookResult::Continue);
            }
            let Some(inferred) = context.artifacts().inferred_parameter_types.as_ref() else {
                return Ok(ExpressionHookResult::Continue);
            };
            let promised = promised(codebase, function, inferred);
            if !promised.is_empty() {
                hold(function.span, promised);
            }
            return Ok(ExpressionHookResult::Continue);
        }
        let Some(function) = context.scope().get_function_like() else {
            return Ok(ExpressionHookResult::Continue);
        };
        if !refinable(function) {
            return Ok(ExpressionHookResult::Continue);
        }
        keep(function.span, context);
        return Ok(ExpressionHookResult::Continue);
    }

    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        if let Some(function) = context.get_closure_metadata(expression)
            && refinable(function)
        {
            take(function.span);
        }
        return Ok(());
    }
}
