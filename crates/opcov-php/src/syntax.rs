use mago_names::ResolvedNames;
use mago_syntax::cst::{
    Access, Argument, ArrayElement, ClassLikeConstantSelector, Expression, Hint, Literal, Variable,
};

pub(crate) const CLASS_CONSTANT: &[u8] = b"class";
pub(crate) const THIS: &[u8] = b"$this";
const LARAVEL_CALLBACK: char = '@';
const STATIC_CALLBACK: &str = "::";
const NAMESPACE_SEPARATOR: char = '\\';

pub(crate) fn is_this(expression: &Expression<'_>) -> bool {
    return matches!(expression, Expression::Variable(Variable::Direct(variable)) if variable.name == THIS);
}

pub(crate) fn string_literal(expression: &Expression<'_>) -> Option<String> {
    let Expression::Literal(Literal::String(string)) = expression else {
        return None;
    };
    return string
        .value
        .map(|value| return String::from_utf8_lossy(value).into_owned());
}

pub(crate) fn class_constant(
    names: &ResolvedNames<'_>,
    expression: &Expression<'_>,
) -> Option<String> {
    let Expression::Access(Access::ClassConstant(access)) = expression else {
        return None;
    };
    let (ClassLikeConstantSelector::Identifier(constant), Expression::Identifier(class)) =
        (&access.constant, access.class)
    else {
        return None;
    };
    return constant
        .value
        .eq_ignore_ascii_case(CLASS_CONSTANT)
        .then(|| return String::from_utf8_lossy(names.get(class)).into_owned());
}

pub(crate) fn class_or_string(
    names: &ResolvedNames<'_>,
    expression: &Expression<'_>,
) -> Option<String> {
    return class_constant(names, expression).or_else(|| return string_literal(expression));
}

pub(crate) const fn argument_value<'a, 'arena>(
    argument: &'a Argument<'arena>,
) -> &'a Expression<'arena> {
    return match argument {
        Argument::Positional(positional) => positional.value,
        Argument::Named(named) => named.value,
    };
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Slot {
    Position(usize),
    Named(String),
}

impl Slot {
    pub(crate) fn of(position: usize, argument: &Argument<'_>) -> Self {
        return match argument {
            Argument::Positional(_) => Self::Position(position),
            Argument::Named(named) => Self::Named(parameter_name(named.name.value)),
        };
    }

    pub(crate) fn binds(&self, position: usize, name: &str, variadic: bool) -> bool {
        return match self {
            Self::Position(at) => *at == position || variadic && position <= *at,
            Self::Named(named) => *named == name,
        };
    }
}

pub(crate) fn parameter_name(name: &[u8]) -> String {
    return String::from_utf8_lossy(name)
        .trim_start_matches('$')
        .to_ascii_lowercase();
}

pub(crate) fn class_callback(text: &str) -> Option<(&str, &str)> {
    return text
        .split_once(LARAVEL_CALLBACK)
        .map(|(class, method)| return (class.trim_start_matches(NAMESPACE_SEPARATOR), method));
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Callback<'t> {
    Function(&'t str),
    Static { class: &'t str, method: &'t str },
    Instance { class: &'t str, method: &'t str },
}

pub(crate) fn callback(text: &str) -> Callback<'_> {
    if let Some((class, method)) = class_callback(text) {
        return Callback::Instance { class, method };
    }
    let text = text.trim_start_matches(NAMESPACE_SEPARATOR);
    return text
        .split_once(STATIC_CALLBACK)
        .map_or(Callback::Function(text), |(class, method)| {
            return Callback::Static { class, method };
        });
}

pub(crate) fn callable_pair<'a, 'arena>(
    expression: &'a Expression<'arena>,
) -> Option<(&'a Expression<'arena>, &'a Expression<'arena>)> {
    let elements = match expression.unparenthesized() {
        Expression::Array(array) => array.elements.as_slice(),
        Expression::LegacyArray(array) => array.elements.as_slice(),
        _ => return None,
    };
    let [ArrayElement::Value(holder), ArrayElement::Value(method)] = elements else {
        return None;
    };
    return (may_be_text(holder.value) && may_be_text(method.value))
        .then_some((holder.value, method.value));
}

const fn may_be_text(expression: &Expression<'_>) -> bool {
    return !matches!(
        expression.unparenthesized(),
        Expression::Literal(
            Literal::Integer(_)
                | Literal::Float(_)
                | Literal::True(_)
                | Literal::False(_)
                | Literal::Null(_)
        ) | Expression::Closure(_)
            | Expression::ArrowFunction(_)
            | Expression::PartialApplication(_)
            | Expression::Array(_)
            | Expression::LegacyArray(_)
            | Expression::List(_)
    );
}

pub(crate) fn hint_classes(
    names: &ResolvedNames<'_>,
    hint: &Hint<'_>,
    own: Option<&str>,
    found: &mut Vec<String>,
) {
    match hint {
        Hint::Identifier(identifier) => {
            found.push(String::from_utf8_lossy(names.get(identifier)).into_owned());
        }
        Hint::Nullable(nullable) => hint_classes(names, nullable.hint, own, found),
        Hint::Parenthesized(parenthesized) => hint_classes(names, parenthesized.hint, own, found),
        Hint::Union(union) => {
            hint_classes(names, union.left, own, found);
            hint_classes(names, union.right, own, found);
        }
        Hint::Intersection(intersection) => {
            hint_classes(names, intersection.left, own, found);
            hint_classes(names, intersection.right, own, found);
        }
        Hint::Self_(_) | Hint::Static(_) => found.extend(own.map(str::to_owned)),
        _ => {}
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum ViewService {
    Factory,
    Finder,
    Blade,
    Livewire,
}

const SERVICES: [(&str, ViewService); 14] = [
    ("view", ViewService::Factory),
    ("Illuminate\\Support\\Facades\\View", ViewService::Factory),
    ("Illuminate\\Contracts\\View\\Factory", ViewService::Factory),
    ("Illuminate\\View\\Factory", ViewService::Factory),
    ("view.finder", ViewService::Finder),
    ("Illuminate\\View\\ViewFinderInterface", ViewService::Finder),
    ("Illuminate\\View\\FileViewFinder", ViewService::Finder),
    ("blade.compiler", ViewService::Blade),
    ("Illuminate\\Support\\Facades\\Blade", ViewService::Blade),
    (
        "Illuminate\\View\\Compilers\\BladeCompiler",
        ViewService::Blade,
    ),
    ("livewire", ViewService::Livewire),
    ("livewire.finder", ViewService::Livewire),
    ("Livewire\\Livewire", ViewService::Livewire),
    ("Livewire\\LivewireManager", ViewService::Livewire),
];
const RESOLVERS: [&[u8]; 2] = [b"app", b"resolve"];
const APPLICATION_PROPERTY: &[u8] = b"app";
const APPLICATION_VARIABLE: &[u8] = b"$app";
const MAKE: &[u8] = b"make";
const GET_FINDER: &[u8] = b"getFinder";
const APP_FACADE: &str = "Illuminate\\Support\\Facades\\App";

fn named_service(name: &str) -> Option<ViewService> {
    let name = name.trim_start_matches(NAMESPACE_SEPARATOR);
    return SERVICES
        .iter()
        .find(|(known, _)| return known.eq_ignore_ascii_case(name))
        .map(|(_, service)| return *service);
}

fn names_function(
    names: &ResolvedNames<'_>,
    function: &mago_syntax::cst::Identifier<'_>,
    wanted: &[u8],
) -> bool {
    return names.get(function).eq_ignore_ascii_case(wanted)
        || function.value().eq_ignore_ascii_case(wanted);
}

fn is_application(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> bool {
    return match expression.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => variable.name == APPLICATION_VARIABLE,
        Expression::Access(Access::Property(access)) => {
            is_this(access.object)
                && matches!(&access.property, mago_syntax::cst::ClassLikeMemberSelector::Identifier(property) if property.value == APPLICATION_PROPERTY)
        }
        Expression::Call(mago_syntax::cst::Call::Function(call)) => {
            matches!(call.function, Expression::Identifier(function) if RESOLVERS.iter().any(|resolver| return names_function(names, function, resolver)))
                && call.argument_list.arguments.is_empty()
        }
        _ => false,
    };
}

fn resolved_service(
    names: &ResolvedNames<'_>,
    arguments: &mago_syntax::cst::ArgumentList<'_>,
) -> Option<ViewService> {
    let first = arguments.arguments.first().map(argument_value)?;
    return class_or_string(names, first.unparenthesized())
        .and_then(|name| return named_service(&name));
}

pub(crate) fn view_service(
    names: &ResolvedNames<'_>,
    expression: &Expression<'_>,
) -> Option<ViewService> {
    use mago_syntax::cst::{Call, ClassLikeMemberSelector};
    return match expression.unparenthesized() {
        Expression::Identifier(class) => named_service(&String::from_utf8_lossy(names.get(class))),
        Expression::Call(Call::Function(call)) => {
            let Expression::Identifier(function) = call.function else {
                return None;
            };
            let resolver = RESOLVERS
                .iter()
                .any(|resolver| return names_function(names, function, resolver));
            if !resolver {
                return None;
            }
            resolved_service(names, &call.argument_list)
        }
        Expression::ArrayAccess(access) if is_application(names, access.array) => {
            string_literal(access.index.unparenthesized())
                .and_then(|name| return named_service(&name))
        }
        Expression::Call(Call::Method(call)) => {
            let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                return None;
            };
            if method.value.eq_ignore_ascii_case(MAKE) && is_application(names, call.object) {
                return resolved_service(names, &call.argument_list);
            }
            (method.value.eq_ignore_ascii_case(GET_FINDER)
                && view_service(names, call.object) == Some(ViewService::Factory))
            .then_some(ViewService::Finder)
        }
        Expression::Call(Call::StaticMethod(call)) => {
            let (Expression::Identifier(class), ClassLikeMemberSelector::Identifier(method)) =
                (call.class, &call.method)
            else {
                return None;
            };
            let class = String::from_utf8_lossy(names.get(class)).into_owned();
            if method.value.eq_ignore_ascii_case(MAKE) && class.eq_ignore_ascii_case(APP_FACADE) {
                return resolved_service(names, &call.argument_list);
            }
            (method.value.eq_ignore_ascii_case(GET_FINDER)
                && named_service(&class) == Some(ViewService::Factory))
            .then_some(ViewService::Finder)
        }
        _ => None,
    };
}
