use std::collections::BTreeMap;

use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Argument, ArgumentList, ClassLikeMemberSelector, Expression, FunctionLikeParameterList,
    Program, StaticMethodCall,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::syntax::{Slot, argument_value};

pub(super) const EVENTS: [&[u8]; 15] = [
    b"retrieved",
    b"saving",
    b"saved",
    b"updating",
    b"updated",
    b"creating",
    b"created",
    b"replicating",
    b"deleting",
    b"deleted",
    b"softDeleted",
    b"restoring",
    b"restored",
    b"forceDeleting",
    b"forceDeleted",
];
const CALLBACK_POSITION: usize = 0;
const CALLBACK_NAME: &str = "callback";
pub(super) const MODEL_POSITION: usize = 0;

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct EventClosures(BTreeMap<u32, Registered>);

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Registered {
    pub(crate) class: String,
    pub(crate) method: String,
}

impl EventClosures {
    pub(crate) fn iter(&self) -> impl Iterator<Item = (u32, &Registered)> {
        return self
            .0
            .iter()
            .map(|(offset, registered)| return (*offset, registered));
    }
}

pub(super) fn event<'arena>(selector: &ClassLikeMemberSelector<'arena>) -> Option<&'arena [u8]> {
    let ClassLikeMemberSelector::Identifier(method) = selector else {
        return None;
    };
    return EVENTS
        .iter()
        .any(|event| return event.eq_ignore_ascii_case(method.value))
        .then_some(method.value);
}

pub(super) fn callback<'ast, 'arena>(
    arguments: &'ast ArgumentList<'arena>,
) -> Option<&'ast Expression<'arena>> {
    let mut found = None;
    for (position, argument) in arguments.arguments.iter().enumerate() {
        if matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some()) {
            return None;
        }
        if Slot::of(position, argument).binds(CALLBACK_POSITION, CALLBACK_NAME, false) {
            found = Some(argument_value(argument));
        }
    }
    return found;
}

pub(super) const fn closure_parameters<'ast, 'arena>(
    expression: &'ast Expression<'arena>,
) -> Option<&'ast FunctionLikeParameterList<'arena>> {
    return match expression {
        Expression::Closure(closure) => Some(&closure.parameter_list),
        Expression::ArrowFunction(arrow) => Some(&arrow.parameter_list),
        _ => None,
    };
}

pub(super) fn untyped_first(parameters: &FunctionLikeParameterList<'_>) -> bool {
    return parameters
        .parameters
        .get(MODEL_POSITION)
        .is_some_and(|parameter| {
            return parameter.hint.is_none()
                && parameter.ampersand.is_none()
                && parameter.ellipsis.is_none();
        });
}

pub(super) fn untyped_closure<'ast, 'arena>(
    call: &'ast StaticMethodCall<'arena>,
) -> Option<&'ast Expression<'arena>> {
    return callback(&call.argument_list).filter(|closure| {
        return closure_parameters(closure).is_some_and(untyped_first);
    });
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, EventClosures> for Collector<'_, 'arena> {
    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        found: &mut EventClosures,
    ) {
        let Expression::Identifier(class) = call.class else {
            return;
        };
        let Some(method) = event(&call.method) else {
            return;
        };
        let Some(closure) = untyped_closure(call) else {
            return;
        };
        found.0.insert(
            closure.span().start.offset,
            Registered {
                class: String::from_utf8_lossy(self.names.get(class)).into_owned(),
                method: String::from_utf8_lossy(method).into_owned(),
            },
        );
    }
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> EventClosures {
    let mut found = EventClosures::default();
    Collector { names }.walk_program(program, &mut found);
    return found;
}
