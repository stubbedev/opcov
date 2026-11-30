use mago_names::ResolvedNames;
use mago_syntax::cst::{
    Access, Argument, ClassLikeConstantSelector, Expression, Literal, Variable,
};

pub(crate) const CLASS_CONSTANT: &[u8] = b"class";
pub(crate) const THIS: &[u8] = b"$this";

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
