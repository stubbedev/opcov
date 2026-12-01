use mago_analyzer::plugin::context::{HookContext, InvocationInfo, ProviderContext};
use mago_analyzer::plugin::hook::{ExpressionHook, HookResult};
use mago_analyzer::plugin::provider::{
    MethodReturnTypeProvider, MethodTarget, Provider, ProviderMeta,
};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::union::TUnion;
use mago_syntax::cst::{
    Argument, ArgumentList, Call, ClassLikeMemberSelector, Expression, Literal,
};

use super::registrations::Authenticated;
use crate::syntax::{Slot, argument_value, string_literal};

static META: ProviderMeta = ProviderMeta::new(
    "opcov-auth-users",
    "The user models of the configured guards",
    "Auth::user(), auth()->user(), $request->user() and a guard's user() return the model of the guard's Eloquent user provider in config/auth.php, or of every guard when the guard is the default one, which the auth middleware may switch with shouldUse",
);
static TARGETS: [MethodTarget; 1] = [MethodTarget::exact(AUTH_FACADE, USER)];

const AUTH_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\Auth";
const AUTHENTICATABLE: &[u8] = b"Illuminate\\Contracts\\Auth\\Authenticatable";
const GUARD: &[u8] = b"Illuminate\\Contracts\\Auth\\Guard";
const FACTORY: &[u8] = b"Illuminate\\Contracts\\Auth\\Factory";
const REQUEST: &[u8] = b"Illuminate\\Http\\Request";
const FRAMEWORK: &[u8] = b"Illuminate\\";
const USER: &[u8] = b"user";
const GUARD_METHOD: &[u8] = b"guard";
const AUTH_FUNCTION: &[u8] = b"auth";
const GUARD_PARAMETER: &str = "guard";
const NAME_PARAMETER: &str = "name";

#[derive(Debug)]
pub(crate) struct AuthUsers(pub(crate) Authenticated);

enum Guarded {
    Named(String),
    Any,
}

const fn named(selector: &ClassLikeMemberSelector<'_>, name: &[u8]) -> bool {
    return matches!(selector, ClassLikeMemberSelector::Identifier(identifier) if identifier.value.eq_ignore_ascii_case(name));
}

fn guarded(arguments: Option<&ArgumentList<'_>>, parameter: &str) -> Guarded {
    let Some(arguments) = arguments else {
        return Guarded::Any;
    };
    let mut chosen = None;
    for (position, argument) in arguments.arguments.iter().enumerate() {
        if matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some()) {
            return Guarded::Any;
        }
        if Slot::of(position, argument).binds(0, parameter, false) {
            chosen = Some(argument_value(argument));
        }
    }
    return chosen
        .filter(|value| {
            return !matches!(
                value.unparenthesized(),
                Expression::Literal(Literal::Null(_))
            );
        })
        .and_then(string_literal)
        .map_or(Guarded::Any, Guarded::Named);
}

fn names_guard(expression: &Expression<'_>) -> Guarded {
    return match expression.unparenthesized() {
        Expression::Call(Call::StaticMethod(call)) if named(&call.method, GUARD_METHOD) => {
            guarded(Some(&call.argument_list), NAME_PARAMETER)
        }
        Expression::Call(Call::Method(call)) if named(&call.method, GUARD_METHOD) => {
            guarded(Some(&call.argument_list), NAME_PARAMETER)
        }
        Expression::Call(Call::NullSafeMethod(call)) if named(&call.method, GUARD_METHOD) => {
            guarded(Some(&call.argument_list), NAME_PARAMETER)
        }
        Expression::Call(Call::Function(call)) if matches!(call.function, Expression::Identifier(function) if function.value().eq_ignore_ascii_case(AUTH_FUNCTION)) => {
            guarded(Some(&call.argument_list), GUARD_PARAMETER)
        }
        _ => Guarded::Any,
    };
}

fn authenticatable(union: &TUnion) -> bool {
    return union.types.iter().all(|atomic| {
        return match atomic {
            TAtomic::Null | TAtomic::Mixed(_) => true,
            TAtomic::Object(TObject::Named(named)) => {
                named.name.as_bytes().eq_ignore_ascii_case(AUTHENTICATABLE)
            }
            _ => false,
        };
    });
}

fn classes(union: &TUnion) -> Vec<&[u8]> {
    return union
        .types
        .iter()
        .filter_map(|atomic| {
            return match atomic {
                TAtomic::Object(TObject::Named(named)) => Some(named.name.as_bytes()),
                _ => None,
            };
        })
        .collect();
}

fn every_is(codebase: &CodebaseMetadata, union: &TUnion, ancestor: &[u8]) -> bool {
    let found = classes(union);
    return !found.is_empty()
        && found.len()
            == union
                .types
                .iter()
                .filter(|atomic| return !atomic.is_null())
                .count()
        && found.iter().all(|class| {
            return class.eq_ignore_ascii_case(ancestor)
                || codebase.is_instance_of(class, ancestor);
        });
}

fn framework_user(codebase: &CodebaseMetadata, union: &TUnion) -> bool {
    return classes(union).iter().all(|class| {
        return codebase
            .get_declaring_method_class(class, USER)
            .is_some_and(|declaring| {
                return declaring
                    .as_bytes()
                    .get(..FRAMEWORK.len())
                    .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(FRAMEWORK));
            });
    });
}

impl AuthUsers {
    fn of(&self, guarded: &Guarded) -> Option<TUnion> {
        return match guarded {
            Guarded::Named(name) => self.0.named(name),
            Guarded::Any => self.0.any(),
        }
        .cloned();
    }

    fn user(
        &self,
        codebase: &CodebaseMetadata,
        object: &Expression<'_>,
        receiver: &TUnion,
        arguments: &ArgumentList<'_>,
    ) -> Option<TUnion> {
        if every_is(codebase, receiver, REQUEST) && framework_user(codebase, receiver) {
            return self.of(&guarded(Some(arguments), GUARD_PARAMETER));
        }
        if every_is(codebase, receiver, FACTORY) {
            return self.of(&Guarded::Any);
        }
        if every_is(codebase, receiver, GUARD) && framework_user(codebase, receiver) {
            return self.of(&names_guard(object));
        }
        return None;
    }
}

impl Provider for AuthUsers {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

impl MethodReturnTypeProvider for AuthUsers {
    fn targets() -> &'static [MethodTarget] {
        return &TARGETS;
    }

    fn get_return_type(
        &self,
        _: &ProviderContext<'_, '_, '_>,
        _: &[u8],
        _: &[u8],
        _: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        return self.of(&Guarded::Any);
    }
}

impl ExpressionHook for AuthUsers {
    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let (object, arguments) = match expression {
            Expression::Call(Call::Method(call)) if named(&call.method, USER) => {
                (call.object, &call.argument_list)
            }
            Expression::Call(Call::NullSafeMethod(call)) if named(&call.method, USER) => {
                (call.object, &call.argument_list)
            }
            _ => return Ok(()),
        };
        if context
            .get_expression_type(expression)
            .is_some_and(|current| return !authenticatable(current))
        {
            return Ok(());
        }
        let Some(receiver) = context.get_expression_type(object).cloned() else {
            return Ok(());
        };
        if let Some(user) = self.user(context.codebase(), object, &receiver, arguments) {
            context.set_expression_type(expression, user);
        }
        return Ok(());
    }
}
