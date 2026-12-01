use std::cell::RefCell;
use std::collections::HashMap;

use mago_analyzer::plugin::context::HookContext;
use mago_analyzer::plugin::hook::{ExpressionHook, ExpressionHookResult, HookResult};
use mago_analyzer::plugin::provider::{Provider, ProviderMeta};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;
use mago_database::file::FileId;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{Call, Expression, StaticMethodCall};
use mago_word::Word;

use super::event_closures::{
    MODEL_POSITION, Registered, closure_parameters, event, untyped_closure, untyped_first,
};
use crate::eloquent;
use crate::hierarchy::TraitUsers;

static META: ProviderMeta = ProviderMeta::new(
    "opcov-model-event-closures",
    "The model a model event closure receives",
    "static::created(function ($model) {...}), Client::created(...) and the other HasEvents and SoftDeletes registrars pass the model that fires the event, so an untyped first parameter is that model",
);

const REGISTRARS: [&[u8]; 2] = [
    b"Illuminate\\Database\\Eloquent\\Concerns\\HasEvents",
    b"Illuminate\\Database\\Eloquent\\SoftDeletes",
];

pub(crate) type Explicit = HashMap<(FileId, u32), Registered>;

#[derive(Debug)]
pub(crate) struct ModelClosures {
    users: TraitUsers,
    explicit: Explicit,
}

thread_local! {
    static PENDING: RefCell<HashMap<Span, TUnion>> = RefCell::new(HashMap::new());
}

fn registers_event(codebase: &CodebaseMetadata, class: &str, method: &[u8]) -> bool {
    return codebase
        .get_declaring_method_class(class.as_bytes(), method)
        .is_some_and(|declaring| {
            return REGISTRARS
                .iter()
                .any(|registrar| return declaring.as_bytes().eq_ignore_ascii_case(registrar));
        })
        && codebase.is_instance_of(class.as_bytes(), eloquent::MODEL.as_bytes());
}

fn object(named: TNamedObject) -> TUnion {
    return TUnion::from_atomic(TAtomic::Object(TObject::Named(named)));
}

impl ModelClosures {
    pub(crate) const fn new(users: TraitUsers, explicit: Explicit) -> Self {
        return Self { users, explicit };
    }

    fn registers(&self, codebase: &CodebaseMetadata, scope: &str, method: &[u8]) -> bool {
        let is_trait = codebase
            .get_class_like(scope.as_bytes())
            .is_some_and(|class| return class.kind.is_trait());
        if !is_trait {
            return registers_event(codebase, scope, method);
        }
        let Some(users) = self.users.get(&scope.to_ascii_lowercase()) else {
            return false;
        };
        return !users.is_empty()
            && users
                .iter()
                .all(|user| return registers_event(codebase, user, method));
    }

    fn late_bound(
        &self,
        codebase: &CodebaseMetadata,
        call: &StaticMethodCall<'_>,
        scope: Word,
    ) -> Option<TUnion> {
        if !matches!(
            call.class,
            Expression::Static(_) | Expression::Self_(_) | Expression::Parent(_)
        ) {
            return None;
        }
        let method = event(&call.method)?;
        let scope = codebase.get_class_like(scope.as_bytes())?.original_name;
        if !self.registers(codebase, &scope.to_string(), method) {
            return None;
        }
        return Some(object(TNamedObject::new_static(scope)));
    }

    fn named(&self, codebase: &CodebaseMetadata, closure: Span) -> Option<TUnion> {
        let registered = self
            .explicit
            .get(&(closure.file_id, closure.start.offset))?;
        if !registers_event(codebase, &registered.class, registered.method.as_bytes()) {
            return None;
        }
        let class = codebase.get_class_like(registered.class.as_bytes())?;
        return Some(object(TNamedObject::new(class.original_name)));
    }
}

impl Provider for ModelClosures {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

impl ExpressionHook for ModelClosures {
    fn before_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<ExpressionHookResult> {
        if let Expression::Call(Call::StaticMethod(call)) = expression {
            if let (Some(closure), Some(scope)) =
                (untyped_closure(call), context.current_class_name())
                && let Some(model) = self.late_bound(context.codebase(), call, scope)
            {
                PENDING.with_borrow_mut(|pending| {
                    pending.insert(closure.span(), model);
                });
            }
            return Ok(ExpressionHookResult::Continue);
        }
        if !closure_parameters(expression).is_some_and(untyped_first) {
            return Ok(ExpressionHookResult::Continue);
        }
        let span = expression.span();
        let Some(model) = PENDING
            .with_borrow(|pending| return pending.get(&span).cloned())
            .or_else(|| return self.named(context.codebase(), span))
        else {
            return Ok(ExpressionHookResult::Continue);
        };
        context
            .artifacts_mut()
            .inferred_parameter_types
            .get_or_insert_with(Default::default)
            .insert(MODEL_POSITION, model);
        return Ok(ExpressionHookResult::Continue);
    }

    fn after_expression(
        &self,
        expression: &Expression<'_>,
        _: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        if let Expression::Call(Call::StaticMethod(call)) = expression
            && let Some(closure) = untyped_closure(call)
        {
            PENDING.with_borrow_mut(|pending| {
                pending.remove(&closure.span());
            });
        }
        return Ok(());
    }
}
