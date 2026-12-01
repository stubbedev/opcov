use std::path::Path;

use mago_codex::metadata::CodebaseMetadata;
use mago_database::file::FileId;
use mago_names::ResolvedNames;
use mago_syntax::cst::{
    BinaryOperator, Call, ClassLikeMemberSelector, Expression, FunctionCall, MagicConstant,
    Program, Statement,
};
use serde::{Deserialize, Serialize};

use crate::index::Index;
use crate::syntax::{argument_value, class_constant, string_literal};

const PEST_FUNCTIONS: &str = "vendor/pestphp/pest/src/Functions.php";
const PEST_PLUGIN: &str = "Pest\\Laravel\\";
const PEST_CONFIGURATION: &str = "tests/Pest.php";
const TESTS: &str = "tests";
const PHPUNIT_CASE: &str = "PHPUnit\\Framework\\TestCase";
const USES: &str = "uses";
const PEST: &str = "pest";
const EXTEND: &str = "extend";
const IN: &str = "in";
const SEPARATOR: char = '/';

pub(crate) fn declared_by_pest(metadata: &CodebaseMetadata, name: &str) -> bool {
    return metadata
        .get_function(name.as_bytes())
        .is_some_and(|function| {
            return function.span.file_id == FileId::new(PEST_FUNCTIONS.as_bytes());
        });
}

pub(crate) fn from_plugin(name: &str) -> bool {
    return name
        .get(..PEST_PLUGIN.len())
        .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(PEST_PLUGIN));
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct Binding {
    classes: Vec<String>,
    within: Option<Vec<String>>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct PestBindings(Vec<Binding>);

impl PestBindings {
    pub(crate) fn extend(&mut self, other: Self) {
        self.0.extend(other.0);
    }
}

fn function_name(call: &FunctionCall<'_>) -> Option<String> {
    let Expression::Identifier(identifier) = call.function else {
        return None;
    };
    let written = String::from_utf8_lossy(identifier.value()).into_owned();
    return Some(written.rsplit('\\').next().unwrap_or_default().to_owned());
}

fn directory(expression: &Expression<'_>) -> Option<String> {
    let expression = expression.unparenthesized();
    if let Some(literal) = string_literal(expression) {
        return Some(literal);
    }
    return match expression {
        Expression::MagicConstant(MagicConstant::Directory(_)) => Some(String::new()),
        Expression::Binary(binary)
            if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
        {
            Some(format!(
                "{}{}",
                directory(binary.lhs)?,
                directory(binary.rhs)?
            ))
        }
        _ => None,
    };
}

fn binding(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> Option<Binding> {
    let mut found = Binding {
        classes: Vec::new(),
        within: None,
    };
    let mut current = expression.unparenthesized();
    loop {
        match current {
            Expression::Call(Call::Method(call)) => {
                let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                    return None;
                };
                let arguments = call.argument_list.arguments.iter().map(argument_value);
                if method.value.eq_ignore_ascii_case(EXTEND.as_bytes()) {
                    found.classes.extend(
                        arguments.filter_map(|argument| return class_constant(names, argument)),
                    );
                } else if method.value.eq_ignore_ascii_case(IN.as_bytes()) {
                    found
                        .within
                        .get_or_insert_with(Vec::new)
                        .extend(arguments.filter_map(directory));
                }
                current = call.object.unparenthesized();
            }
            Expression::Call(Call::Function(call)) => {
                let name = function_name(call)?;
                if name.eq_ignore_ascii_case(USES) {
                    found.classes.extend(
                        call.argument_list
                            .arguments
                            .iter()
                            .map(argument_value)
                            .filter_map(|argument| return class_constant(names, argument)),
                    );
                } else if !name.eq_ignore_ascii_case(PEST) {
                    return None;
                }
                return (!found.classes.is_empty()).then_some(found);
            }
            _ => return None,
        }
    }
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> PestBindings {
    return PestBindings(
        program
            .statements
            .iter()
            .filter_map(|statement| {
                let Statement::Expression(statement) = statement else {
                    return None;
                };
                return binding(names, statement.expression);
            })
            .collect(),
    );
}

fn bound_class(index: &Index, binding: &Binding) -> Option<String> {
    return binding.classes.iter().find_map(|class| {
        let metadata = index.metadata.get_class_like(class.as_bytes())?;
        return (!index.metadata.trait_exists(class.as_bytes()))
            .then(|| return metadata.original_name.to_string());
    });
}

fn covers(within: &[String], path: &str) -> bool {
    let relative = path
        .strip_prefix(TESTS)
        .map(|rest| return rest.trim_start_matches(SEPARATOR));
    let Some(relative) = relative else {
        return false;
    };
    return within.iter().any(|directory| {
        let directory = directory.trim_matches(SEPARATOR);
        return directory.is_empty()
            || Path::new(relative).starts_with(directory)
            || relative == directory;
    });
}

pub(crate) fn test_case(index: &Index, path: &str) -> String {
    let bindings = |source_path: &str| {
        return index
            .positions
            .get(source_path)
            .and_then(|position| return index.sources.get(*position))
            .map_or_else(Vec::new, |source| {
                return source.record.hooks.pest().0.clone();
            });
    };
    let own = bindings(path)
        .into_iter()
        .filter(|binding| return binding.within.is_none())
        .find_map(|binding| return bound_class(index, &binding));
    let configured = || {
        return bindings(PEST_CONFIGURATION)
            .into_iter()
            .filter(|binding| {
                return binding
                    .within
                    .as_deref()
                    .is_some_and(|within| return covers(within, path));
            })
            .find_map(|binding| return bound_class(index, &binding));
    };
    return own
        .or_else(configured)
        .unwrap_or_else(|| return PHPUNIT_CASE.to_owned());
}
