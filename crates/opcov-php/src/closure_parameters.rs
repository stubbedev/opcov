use std::cell::RefCell;
use std::collections::HashMap;
use std::hash::BuildHasher;

use mago_analyzer::plugin::context::HookContext;
use mago_analyzer::plugin::hook::{ExpressionHook, ExpressionHookResult, HookResult};
use mago_analyzer::plugin::provider::{Provider, ProviderMeta};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::{FunctionLikeKind, FunctionLikeMetadata};
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::comparator::ComparisonResult;
use mago_codex::ttype::comparator::union_comparator::is_contained_by;
use mago_codex::ttype::union::TUnion;
use mago_span::Span;
use mago_syntax::cst::Expression;
use mago_word::Word;

static META: ProviderMeta = ProviderMeta::new(
    "opcov-closure-parameters",
    "Type arguments of closure parameters hinted with a bare generic class",
    "A closure parameter hinted with a generic class and no type arguments takes the narrower type the callable it is passed as promises, such as the Collection<int, TValue> a builder's chunk passes its callback",
);

type Promised = Vec<(Word, TUnion)>;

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

fn refinable(codebase: &CodebaseMetadata, function: &FunctionLikeMetadata) -> bool {
    return matches!(
        function.kind,
        FunctionLikeKind::Closure | FunctionLikeKind::ArrowFunction
    ) && function
        .parameters
        .iter()
        .any(|parameter| return bare_generic(codebase, parameter));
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
            return !parameter.flags.is_by_reference() && bare_generic(codebase, parameter);
        })
        .filter_map(|(position, parameter)| {
            let narrower = inferred.get(&position)?;
            let declared = &parameter.get_type_metadata()?.type_union;
            let contained = !narrower.is_mixed()
                && !narrower.is_nullable()
                && fits(codebase, narrower, declared);
            return contained.then(|| return (parameter.get_name().0, narrower.clone()));
        })
        .collect();
}

fn take(span: Span) -> Option<Promised> {
    return PENDING.with_borrow_mut(|pending| return pending.remove(&span));
}

fn hold(span: Span, promised: Promised) {
    PENDING.with_borrow_mut(|pending| {
        pending.insert(span, promised);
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
            if !refinable(codebase, function) {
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
        if !refinable(codebase, function) {
            return Ok(ExpressionHookResult::Continue);
        }
        let Some(promised) = take(function.span) else {
            return Ok(ExpressionHookResult::Continue);
        };
        let (bound, unbound): (Promised, Promised) = promised.into_iter().partition(|(name, _)| {
            return context.block_context().locals.contains_key(name);
        });
        for (name, narrower) in bound {
            context.set_variable_type(name.as_bytes(), narrower);
        }
        if !unbound.is_empty() {
            hold(function.span, unbound);
        }
        return Ok(ExpressionHookResult::Continue);
    }

    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        if let Some(function) = context.get_closure_metadata(expression)
            && refinable(context.codebase(), function)
        {
            take(function.span);
        }
        return Ok(());
    }
}
