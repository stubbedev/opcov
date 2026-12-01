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
