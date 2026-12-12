use mago_analyzer::plugin::context::HookContext;
use mago_analyzer::plugin::hook::{ExpressionHook, HookResult};
use mago_analyzer::plugin::provider::{Provider, ProviderMeta};
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_syntax::cst::{Access, ClassLikeMemberSelector, Expression};

use super::model::{Attribute, MODEL, attribute};

static META: ProviderMeta = ProviderMeta::new(
    "opcov-model-attributes",
    "Eloquent attributes typed by the model",
    "Types $model->attribute by the model's casts, accessors and attribute types where the analyzer only sees Model::__get",
);

#[derive(Debug)]
pub(super) struct ModelAttributes;

impl Provider for ModelAttributes {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

impl ExpressionHook for ModelAttributes {
    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let Expression::Access(Access::Property(access)) = expression else {
            return Ok(());
        };
        let ClassLikeMemberSelector::Identifier(name) = &access.property else {
            return Ok(());
        };
        if context
            .get_expression_type(expression)
            .is_some_and(|recorded| return !recorded.is_mixed())
        {
            return Ok(());
        }
        let Some(receiver) = context.get_expression_type(access.object) else {
            return Ok(());
        };
        let [TAtomic::Object(TObject::Named(model))] = receiver.types.as_ref() else {
            return Ok(());
        };
        let model = model.name;
        let codebase = context.codebase();
        if !codebase.is_instance_of(model.as_bytes(), MODEL) {
            return Ok(());
        }
        if let Attribute::Typed(typed) =
            attribute(codebase, model, &String::from_utf8_lossy(name.value))
        {
            context.set_expression_type(expression, typed);
        }
        return Ok(());
    }
}
