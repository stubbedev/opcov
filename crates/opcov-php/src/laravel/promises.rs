use mago_analyzer::plugin::context::{HookContext, InvocationInfo, ProviderContext};
use mago_analyzer::plugin::hook::{ExpressionHook, HookResult};
use mago_analyzer::plugin::provider::{
    MethodReturnTypeProvider, MethodTarget, Provider, ProviderMeta,
};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::expander::StaticClassType;
use mago_codex::ttype::union::TUnion;
use mago_syntax::cst::{Argument, Call, ClassLikeMemberSelector, Expression};

use super::members::{Binding, declared_return};
use crate::closure_parameters::fits;
use crate::stubs::{promises, without_promises};

static META: ProviderMeta = ProviderMeta::new(
    "opcov-promises",
    "Methods an opcov stub interface promises on an intersection",
    "On a receiver typed Class&Promise, where Promise is an interface from opcov's stubs such as NonEmptyCollection, a call the promise's own declaration accepts returns what the promise declares, the narrowest declaration of the intersection; any other call's result does not inherit the promise",
);
static TARGETS: [MethodTarget; 1] = [MethodTarget::any_class(b"*")];

#[derive(Debug)]
pub(super) struct Promises;

impl Provider for Promises {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

fn promised(
    codebase: &CodebaseMetadata,
    receiver: &TNamedObject,
    method: &[u8],
    arguments: &[Option<&TUnion>],
) -> Option<TUnion> {
    return promises(codebase, receiver).find_map(|promise| {
        let declared = codebase.get_method(promise.name.as_bytes(), method)?;
        if arguments.len() > declared.parameters.len() {
            return None;
        }
        let accepted = arguments
            .iter()
            .zip(&declared.parameters)
            .all(|(given, parameter)| {
                let Some(given) = given else {
                    return false;
                };
                return parameter.get_type_metadata().is_none_or(|accepted| {
                    return fits(codebase, given, &accepted.type_union);
                });
            });
        if !accepted {
            return None;
        }
        let returned = declared_return(declared)?;
        return Some(Binding::for_object(codebase, promise.clone()).bind(codebase, returned));
    });
}

fn carries_promises(codebase: &CodebaseMetadata, union: &TUnion) -> bool {
    return union.types.iter().any(|atomic| {
        return matches!(atomic, TAtomic::Object(TObject::Named(named)) if promises(codebase, named).next().is_some());
    });
}

impl MethodReturnTypeProvider for Promises {
    fn targets() -> &'static [MethodTarget] {
        return &TARGETS;
    }

    fn get_return_type(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        _class_name: &[u8],
        method_name: &[u8],
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        let StaticClassType::Object(TObject::Named(receiver)) =
            &invocation.inner().target.get_method_context()?.class_type
        else {
            return None;
        };
        let arguments: Vec<Option<&TUnion>> = invocation
            .arguments()
            .iter()
            .map(|argument| {
                if !argument.is_positional() || argument.is_unpacked() {
                    return None;
                }
                return context.get_expression_type(argument.value()?);
            })
            .collect();
        return promised(context.codebase(), receiver, method_name, &arguments);
    }
}

impl ExpressionHook for Promises {
    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let Expression::Call(Call::Method(call)) = expression else {
            return Ok(());
        };
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return Ok(());
        };
        let codebase = context.codebase();
        let Some(returned) = context
            .get_expression_type(expression)
            .filter(|returned| return carries_promises(codebase, returned))
        else {
            return Ok(());
        };
        let Some(receiver) = context.get_expression_type(call.object) else {
            return Ok(());
        };
        let arguments: Vec<Option<&TUnion>> = call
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
        let decided = receiver.types.iter().all(|atomic| {
            return match atomic {
                TAtomic::Object(TObject::Named(named)) => {
                    promises(codebase, named).next().is_none()
                        || promised(codebase, named, method.value, &arguments).is_some()
                }
                _ => true,
            };
        });
        if decided {
            return Ok(());
        }
        let stripped = without_promises(codebase, returned);
        context.set_expression_type(expression, stripped);
        return Ok(());
    }
}
