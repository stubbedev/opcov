use mago_analyzer::plugin::context::{HookContext, InvocationInfo, ProviderContext};
use std::collections::HashSet;
use std::rc::Rc;

use mago_analyzer::plugin::hook::{ExpressionHook, FunctionCallHook, HookResult, StatementHook};
use mago_analyzer::plugin::provider::{
    MethodReturnTypeProvider, MethodTarget, Provider, ProviderMeta,
};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::expander::StaticClassType;
use mago_codex::ttype::union::TUnion;
use mago_syntax::cst::{
    Argument, ArgumentList, Call, ClassLikeMemberSelector, Expression, FunctionCall, Statement,
};
use mago_word::Word;

use super::members::{Binding, declared_return, key as key_word};
use super::model::{Attribute, MODEL, attribute};
use crate::closure_parameters::fits;
use crate::stubs::{is_promise, promised_methods, promises, without_promises};
use crate::types::literal_strings;

const GROUP_BY: &[u8] = b"groupBy";
const NESTED_KEY: char = '.';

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

enum Promised {
    Declared(TUnion),
    Kept(TNamedObject),
}

fn bare_promise(codebase: &CodebaseMetadata, returned: &TUnion) -> Option<TNamedObject> {
    let [TAtomic::Object(TObject::Named(named))] = returned.types.as_ref() else {
        return None;
    };
    return (named.get_intersection_types().is_none() && is_promise(codebase, named))
        .then(|| return named.clone());
}

fn group_key_scalar(union: &TUnion) -> bool {
    return !union.types.is_empty()
        && union.types.iter().all(|atomic| {
            return matches!(
                atomic,
                TAtomic::Scalar(_)
                    | TAtomic::Null
                    | TAtomic::Object(TObject::Named(_) | TObject::Enum(_))
            );
        });
}

fn grouped_by_scalar(codebase: &CodebaseMetadata, promise: &TNamedObject, key: &TUnion) -> bool {
    let [key] = literal_strings(key).try_into().unwrap_or_default();
    if key.is_empty() || key.contains(NESTED_KEY) {
        return false;
    }
    let Some([_, items]) = promise.get_type_parameters() else {
        return false;
    };
    return !items.types.is_empty()
        && items.types.iter().all(|atomic| {
            let TAtomic::Object(TObject::Named(item)) = atomic else {
                return false;
            };
            if !codebase.is_instance_of(item.name.as_bytes(), MODEL) {
                return false;
            }
            let lineage = std::iter::once(item.name).chain(
                codebase
                    .all_class_like_descendants
                    .get(&key_word(item.name.as_bytes()))
                    .into_iter()
                    .flatten()
                    .copied(),
            );
            return lineage.into_iter().all(|model| {
                return match attribute(codebase, model, &key) {
                    Attribute::Raw => true,
                    Attribute::Typed(typed) => group_key_scalar(&typed),
                    Attribute::Unknown => false,
                };
            });
        });
}

fn framework_declared(codebase: &CodebaseMetadata, class: &[u8], method: &[u8]) -> bool {
    return codebase
        .get_declaring_method_class(class, method)
        .is_some_and(|declaring| {
            return declaring
                .as_bytes()
                .get(..ILLUMINATE.len())
                .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(ILLUMINATE));
        });
}

fn framework_everywhere(codebase: &CodebaseMetadata, class: Word, method: &[u8]) -> bool {
    return framework_declared(codebase, class.as_bytes(), method)
        && codebase
            .all_class_like_descendants
            .get(&key_word(class.as_bytes()))
            .into_iter()
            .flatten()
            .all(|descendant| {
                return codebase
                    .get_declaring_method_class(descendant.as_bytes(), method)
                    .is_none_or(|_| {
                        return framework_declared(codebase, descendant.as_bytes(), method);
                    });
            });
}

fn promised(
    codebase: &CodebaseMetadata,
    receiver: &TNamedObject,
    method: &[u8],
    arguments: &[Option<&TUnion>],
) -> Option<Promised> {
    if !framework_everywhere(codebase, receiver.name, method) {
        return None;
    }
    return promises(codebase, receiver).find_map(|promise| {
        let declared = codebase.get_method(promise.name.as_bytes(), method)?;
        if arguments.len() > declared.parameters.len() {
            return None;
        }
        let binding = Binding::for_object(codebase, promise.clone());
        let accepted = arguments
            .iter()
            .zip(&declared.parameters)
            .all(|(given, parameter)| {
                let Some(given) = given else {
                    return false;
                };
                return parameter.get_type_metadata().is_none_or(|accepted| {
                    return fits(
                        codebase,
                        given,
                        &binding.bind(codebase, &accepted.type_union),
                    );
                });
            });
        if !accepted {
            return None;
        }
        if method.eq_ignore_ascii_case(GROUP_BY)
            && !arguments
                .first()
                .copied()
                .flatten()
                .is_some_and(|key| return grouped_by_scalar(codebase, promise, key))
        {
            return None;
        }
        let returned = declared_return(declared)?;
        if let Some(kept) = bare_promise(codebase, returned) {
            return Some(Promised::Kept(kept));
        }
        return Some(Promised::Declared(binding.bind(codebase, returned)));
    });
}

fn kept(codebase: &CodebaseMetadata, returned: &TUnion, promise: &TNamedObject) -> Option<TUnion> {
    let hosts: Vec<&TAtomic> = returned
        .types
        .iter()
        .filter(|atomic| {
            return !matches!(atomic, TAtomic::Object(TObject::Named(named)) if is_promise(codebase, named));
        })
        .collect();
    let [host] = hosts.as_slice() else {
        return None;
    };
    let host = without_promises(codebase, &TUnion::from_atomic((*host).clone()));
    let [TAtomic::Object(TObject::Named(host))] = host.types.as_ref() else {
        return None;
    };
    let parameters = host.get_type_parameters()?;
    let arity = codebase
        .get_class_like(promise.name.as_bytes())?
        .template_types
        .len();
    if parameters.len() != arity {
        return None;
    }
    let mut joined = host.clone();
    joined.add_intersection_type(TAtomic::Object(TObject::Named(
        TNamedObject::new_with_type_parameters(promise.name, Some(parameters.to_vec())),
    )));
    return Some(TUnion::from_atomic(TAtomic::Object(TObject::Named(joined))));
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
        return match promised(context.codebase(), receiver, method_name, &arguments)? {
            Promised::Declared(returned) => Some(returned),
            Promised::Kept(_) => None,
        };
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
        let Some(returned) = context.get_expression_type(expression) else {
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
        let mut decided = true;
        let mut keeping = None;
        for atomic in receiver.types.iter() {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                continue;
            };
            if promises(codebase, named).next().is_none() {
                continue;
            }
            match promised(codebase, named, method.value, &arguments) {
                None => decided = false,
                Some(Promised::Kept(promise)) => keeping = Some(promise),
                Some(Promised::Declared(_)) => {}
            }
        }
        let typed = match (decided, keeping) {
            (true, Some(promise)) => kept(codebase, returned, &promise)
                .unwrap_or_else(|| return without_promises(codebase, returned)),
            (false, _) if carries_promises(codebase, returned) => {
                without_promises(codebase, returned)
            }
            (true, None) | (false, _) => return Ok(()),
        };
        context.set_expression_type(expression, typed);
        return Ok(());
    }
}

static FORGETTING: ProviderMeta = ProviderMeta::new(
    "opcov-forgetting-promises",
    "Promises on mutable collections forgotten when code may run",
    "A collection is an object, so any call, construction, write to anything but a local array or unset of anything but a local array element may empty it through another reference; after one, no variable keeps an opcov stub interface such as NonEmptyCollection, except after a call of a framework collection method the interface declares or of a pure function given no callable",
);
const ENUMERABLE: &[u8] = b"Illuminate\\Support\\Enumerable";
const ILLUMINATE: &[u8] = b"illuminate\\";

#[derive(Debug)]
pub(super) struct Forgetting {
    declared: HashSet<Word>,
}

impl Forgetting {
    pub(super) fn new(codebase: &CodebaseMetadata) -> Self {
        return Self {
            declared: promised_methods(codebase),
        };
    }

    fn harmless_method(
        &self,
        context: &HookContext<'_, '_>,
        object: &Expression<'_>,
        method: &ClassLikeMemberSelector<'_>,
    ) -> bool {
        let ClassLikeMemberSelector::Identifier(method) = method else {
            return false;
        };
        if !self.declared.contains(&key_word(method.value)) {
            return false;
        }
        let codebase = context.codebase();
        return context.get_expression_type(object).is_some_and(|receiver| {
            return !receiver.types.is_empty()
                && receiver.types.iter().all(|atomic| {
                    let TAtomic::Object(TObject::Named(named)) = atomic else {
                        return false;
                    };
                    return codebase.is_instance_of(named.name.as_bytes(), ENUMERABLE)
                        && framework_everywhere(codebase, named.name, method.value);
                });
        });
    }
}

impl Provider for Forgetting {
    fn meta() -> &'static ProviderMeta {
        return &FORGETTING;
    }
}

fn forget(context: &mut HookContext<'_, '_>) {
    let codebase = context.codebase();
    let carrying: Vec<(Word, TUnion)> = context
        .block_context()
        .locals
        .iter()
        .filter(|(_, typed)| return carries_promises_deep(codebase, typed))
        .map(|(name, typed)| return (*name, without_promises(codebase, typed)))
        .collect();
    for (name, stripped) in carrying {
        context
            .block_context_mut()
            .locals
            .insert(name, Rc::new(stripped));
    }
}

fn carries_promises_deep(codebase: &CodebaseMetadata, union: &TUnion) -> bool {
    return without_promises(codebase, union) != *union;
}

fn passes_callable(context: &HookContext<'_, '_>, arguments: &ArgumentList<'_>) -> bool {
    return arguments.arguments.iter().any(|argument| {
        let value = argument.value();
        return matches!(
            value.unparenthesized(),
            Expression::Closure(_)
                | Expression::ArrowFunction(_)
                | Expression::PartialApplication(_)
        ) || context.get_expression_type(value).is_none_or(|typed| {
            return typed.types.iter().any(|atomic| {
                return !matches!(
                    atomic,
                    TAtomic::Scalar(_) | TAtomic::Null | TAtomic::Array(_)
                );
            });
        });
    });
}

fn array_typed(context: &HookContext<'_, '_>, expression: &Expression<'_>) -> bool {
    return context
        .get_expression_type(expression)
        .is_some_and(|typed| {
            return !typed.types.is_empty()
                && typed
                    .types
                    .iter()
                    .all(|atomic| return matches!(atomic, TAtomic::Array(_)));
        });
}

fn plain_write(context: &HookContext<'_, '_>, target: &Expression<'_>) -> bool {
    return match target.unparenthesized() {
        Expression::Variable(_) => true,
        Expression::ArrayAccess(access) => {
            array_typed(context, access.array) && plain_write(context, access.array)
        }
        Expression::ArrayAppend(append) => {
            array_typed(context, append.array) && plain_write(context, append.array)
        }
        Expression::List(list) => list.elements.iter().all(|element| {
            return element
                .get_value()
                .is_none_or(|value| return plain_write(context, value));
        }),
        Expression::Array(array) => array.elements.iter().all(|element| {
            return element
                .get_value()
                .is_none_or(|value| return plain_write(context, value));
        }),
        _ => false,
    };
}

impl StatementHook for Forgetting {
    fn after_statement(
        &self,
        statement: &Statement<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let Statement::Unset(unset) = statement else {
            return Ok(());
        };
        if !unset
            .values
            .iter()
            .all(|value| return plain_write(context, value))
        {
            forget(context);
        }
        return Ok(());
    }
}

impl ExpressionHook for Forgetting {
    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let harmless = match expression {
            Expression::Assignment(assignment) => plain_write(context, assignment.lhs),
            Expression::Call(Call::Method(call)) => {
                self.harmless_method(context, call.object, &call.method)
            }
            Expression::Call(Call::NullSafeMethod(call)) => {
                self.harmless_method(context, call.object, &call.method)
            }
            Expression::Call(Call::StaticMethod(_)) | Expression::Instantiation(_) => false,
            _ => return Ok(()),
        };
        if !harmless {
            forget(context);
        }
        return Ok(());
    }
}

impl FunctionCallHook for Forgetting {
    fn after_function_call(
        &self,
        call: &FunctionCall<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let pure = context.resolved_function().is_some_and(|name| {
            return context
                .codebase()
                .get_function(name.as_bytes())
                .is_some_and(|function| return function.flags.is_pure());
        });
        if !pure || passes_callable(context, &call.argument_list) {
            forget(context);
        }
        return Ok(());
    }
}
