use std::collections::BTreeSet;

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    AnonymousClass, ArgumentList, Array, ArrayElement, ArrowFunction, Call,
    ClassLikeMemberSelector, Closure, Expression, LegacyArray, Method, MethodBody, MethodCall,
    Return,
};
use mago_syntax::walker::Walker;

use crate::syntax::{argument_value, class_constant};

const MIDDLEWARE: &[u8] = b"middleware";
const JOB: &[u8] = b"job";
const THROUGH: &[u8] = b"through";
const DISPATCH: &[u8] = b"dispatch";
const DISPATCHES: [&[u8]; 3] = [DISPATCH, b"dispatchIf", b"dispatchUnless"];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, serde::Serialize, serde::Deserialize)]
pub(crate) enum Listed {
    Class(String),
    Made { class: String, method: String },
}

#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, serde::Serialize, serde::Deserialize,
)]
pub(crate) enum Made {
    Called,
    Declaring,
}

#[derive(Debug, Clone, Default, serde::Serialize, serde::Deserialize)]
pub(crate) struct Queued {
    listed: BTreeSet<(String, Listed)>,
    scheduled: BTreeSet<String>,
    through: BTreeSet<Listed>,
    factories: BTreeSet<(String, String, Made)>,
}

fn elements<'a, 'arena>(expression: &'a Expression<'arena>) -> Vec<&'a Expression<'arena>> {
    let (Expression::Array(Array { elements, .. })
    | Expression::LegacyArray(LegacyArray { elements, .. })) = expression.unparenthesized()
    else {
        return vec![expression];
    };
    return elements
        .iter()
        .filter_map(|element| {
            return match element {
                ArrayElement::Value(value) => Some(value.value),
                ArrayElement::KeyValue(pair) => Some(pair.value),
                ArrayElement::Variadic(_) | ArrayElement::Missing(_) => None,
            };
        })
        .collect();
}

fn named(selector: &ClassLikeMemberSelector<'_>, names: &[&[u8]]) -> bool {
    let ClassLikeMemberSelector::Identifier(selector) = selector else {
        return false;
    };
    return names
        .iter()
        .any(|name| return selector.value.eq_ignore_ascii_case(name));
}

fn dispatched(names: &ResolvedNames<'_>, object: &Expression<'_>) -> bool {
    let mut current = object.unparenthesized();
    while let Expression::Call(Call::Method(call)) = current {
        current = call.object.unparenthesized();
    }
    return match current {
        Expression::Instantiation(_) => true,
        Expression::Call(Call::StaticMethod(call)) => named(&call.method, &DISPATCHES),
        Expression::Call(Call::Function(call)) => match call.function {
            Expression::Identifier(function) => {
                names.get(function).eq_ignore_ascii_case(DISPATCH)
                    || function.value().eq_ignore_ascii_case(DISPATCH)
            }
            _ => false,
        },
        _ => false,
    };
}

fn listed(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> Option<Listed> {
    let mut current = expression.unparenthesized();
    while let Expression::Call(Call::Method(call)) = current {
        current = call.object.unparenthesized();
    }
    let text = |class| return String::from_utf8_lossy(names.get(class)).into_owned();
    return match current {
        Expression::Instantiation(instantiation) => match instantiation.class {
            Expression::Identifier(class) => Some(Listed::Class(text(class))),
            _ => None,
        },
        Expression::Call(Call::StaticMethod(call)) => match (call.class, &call.method) {
            (Expression::Identifier(class), ClassLikeMemberSelector::Identifier(method)) => {
                Some(Listed::Made {
                    class: text(class),
                    method: String::from_utf8_lossy(method.value).into_owned(),
                })
            }
            _ => None,
        },
        other => class_constant(names, other).map(Listed::Class),
    };
}

impl Queued {
    pub(crate) fn extend(&mut self, other: Self) {
        self.listed.extend(other.listed);
        self.scheduled.extend(other.scheduled);
        self.through.extend(other.through);
        self.factories.extend(other.factories);
    }

    pub(crate) fn middleware(&self) -> impl Iterator<Item = (&str, &Listed)> {
        return self
            .listed
            .iter()
            .map(|(holder, middleware)| return (holder.as_str(), middleware));
    }

    pub(crate) fn scheduled(&self, class: &str) -> bool {
        return self
            .scheduled
            .iter()
            .any(|scheduled| return scheduled.eq_ignore_ascii_case(class));
    }

    pub(crate) fn passed_through(&self) -> impl Iterator<Item = &Listed> {
        return self.through.iter();
    }

    pub(crate) fn schedule(
        &mut self,
        names: &ResolvedNames<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
    ) {
        if !named(selector, &[JOB]) {
            return;
        }
        if let Some(Listed::Class(class)) = arguments
            .arguments
            .first()
            .and_then(|argument| return listed(names, argument_value(argument)))
        {
            self.scheduled.insert(class);
        }
    }

    pub(crate) fn method_call(&mut self, names: &ResolvedNames<'_>, call: &MethodCall<'_>) {
        self.schedule(names, &call.method, &call.argument_list);
        if !named(&call.method, &[THROUGH]) || !dispatched(names, call.object) {
            return;
        }
        let Some(argument) = call.argument_list.arguments.first() else {
            return;
        };
        self.through.extend(
            elements(argument_value(argument))
                .into_iter()
                .filter_map(|element| return listed(names, element)),
        );
    }

    pub(crate) fn made_by(&self, class: &str, method: &str) -> Option<Made> {
        return self
            .factories
            .iter()
            .find(|(factory, name, _)| {
                return factory.eq_ignore_ascii_case(class) && name.eq_ignore_ascii_case(method);
            })
            .map(|(_, _, made)| return *made);
    }

    pub(crate) fn collect(&mut self, names: &ResolvedNames<'_>, holder: &str, method: &Method<'_>) {
        let listing = method.name.value.eq_ignore_ascii_case(MIDDLEWARE);
        let factory = method.is_static();
        if !listing && !factory {
            return;
        }
        let MethodBody::Concrete(body) = &method.body else {
            return;
        };
        let mut returns = Returns::default();
        Returned { names }.walk_block(body, &mut returns);
        if let (true, Some(made)) = (factory, returns.own) {
            self.factories.insert((
                holder.to_owned(),
                String::from_utf8_lossy(method.name.value).into_owned(),
                made,
            ));
        }
        if listing {
            self.listed.extend(
                returns
                    .listed
                    .into_iter()
                    .map(|middleware| return (holder.to_owned(), middleware)),
            );
        }
    }
}

#[derive(Default)]
struct Returns {
    listed: Vec<Listed>,
    own: Option<Made>,
    nested: usize,
}

struct Returned<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Returns> for Returned<'_, 'arena> {
    fn walk_in_closure(&self, _: &'ast Closure<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_add(1);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_sub(1);
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_add(1);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_sub(1);
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_add(1);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_sub(1);
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, returns: &mut Returns) {
        if returns.nested > 0 {
            return;
        }
        let Some(value) = statement.value else {
            return;
        };
        if let Expression::Instantiation(instantiation) = value.unparenthesized() {
            match instantiation.class {
                Expression::Static(_) => returns.own = Some(Made::Called),
                Expression::Self_(_) => returns.own = Some(Made::Declaring),
                _ => {}
            }
        }
        if !matches!(
            value.unparenthesized(),
            Expression::Array(_) | Expression::LegacyArray(_)
        ) {
            return;
        }
        returns.listed.extend(
            elements(value)
                .into_iter()
                .filter_map(|element| return listed(self.names, element)),
        );
    }
}
