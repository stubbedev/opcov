use std::cell::RefCell;
use std::collections::{HashMap, HashSet};

use mago_analyzer::plugin::context::{HookContext, InvocationInfo, ProviderContext};
use mago_analyzer::plugin::hook::{ExpressionHook, ExpressionHookResult, HookResult};
use mago_analyzer::plugin::provider::{
    MethodReturnTypeProvider, MethodTarget, Provider, ProviderMeta,
};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{get_int, get_nullable_int};
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Argument, ArgumentList, ArrayElement, Call, ClassLikeMemberSelector, Expression,
};
use mago_word::Word;

use super::descendants;
use super::members::{Binding, declared_return, key, object, object_union};
use super::model::{Attribute, ELOQUENT_BUILDER, MODEL, attribute};
use crate::eloquent::{Lookup, class_attribute};
use crate::schema::{Nullability, Schema, default_connection, table_of};
use crate::syntax::string_literal;
use crate::types::literal_strings;

static META: ProviderMeta = ProviderMeta::new(
    "opcov-plucked-columns",
    "Values plucked from an Eloquent builder typed by the model's column",
    "Model::query()->...->pluck('column') returns the column's cast or accessor type, or an integer for an integer column the migrations declare, nullable unless declared NOT NULL; only when the query visibly starts from the model and selects nothing that could stand in for the column",
);
static ROOT_META: ProviderMeta = ProviderMeta::new(
    "opcov-plucked-roots",
    "Static calls that start an Eloquent query of a model",
    "Notes the static query() calls on a model with no global scope that builds its queries the framework's way, so a pluck() chained on them can be typed",
);
const PLUCK: &[u8] = b"pluck";
const MODEL_GETTER: &[u8] = b"getModel";
const COLUMN_POSITION: usize = 0;
const COLUMN_NAME: &[u8] = b"column";
const TABLE_SEPARATOR: char = '.';
const ALIAS: &str = " as ";
const WILDCARD: &str = "*";
const FRAMEWORK: &[u8] = b"illuminate\\database\\";
const SCOPED_BY: &str = "Illuminate\\Database\\Eloquent\\Attributes\\ScopedBy";
const STARTS: [&[u8]; 2] = [b"query", b"newModelQuery"];
const SELECT: &[u8] = b"select";
const ADD_SELECT: &[u8] = b"addSelect";
const BUILDING: [&[u8]; 8] = [
    b"query",
    b"newQuery",
    b"newModelQuery",
    b"newQueryWithoutScopes",
    b"newQueryWithoutRelationships",
    b"newEloquentBuilder",
    b"newBaseQueryBuilder",
    b"registerGlobalScopes",
];
const FILTERS: [&[u8]; 74] = [
    b"where",
    b"orWhere",
    b"whereNot",
    b"orWhereNot",
    b"whereIn",
    b"orWhereIn",
    b"whereNotIn",
    b"orWhereNotIn",
    b"whereIntegerInRaw",
    b"whereIntegerNotInRaw",
    b"whereNull",
    b"orWhereNull",
    b"whereNotNull",
    b"orWhereNotNull",
    b"whereBetween",
    b"orWhereBetween",
    b"whereNotBetween",
    b"orWhereNotBetween",
    b"whereBetweenColumns",
    b"whereDate",
    b"whereTime",
    b"whereDay",
    b"whereMonth",
    b"whereYear",
    b"whereColumn",
    b"orWhereColumn",
    b"whereRaw",
    b"orWhereRaw",
    b"whereExists",
    b"orWhereExists",
    b"whereNotExists",
    b"whereKey",
    b"whereKeyNot",
    b"whereLike",
    b"whereNotLike",
    b"whereAny",
    b"whereAll",
    b"whereNone",
    b"whereHas",
    b"orWhereHas",
    b"whereDoesntHave",
    b"orWhereDoesntHave",
    b"has",
    b"orHas",
    b"doesntHave",
    b"orDoesntHave",
    b"whereRelation",
    b"orWhereRelation",
    b"whereBelongsTo",
    b"withWhereHas",
    b"orderBy",
    b"orderByDesc",
    b"orderByRaw",
    b"latest",
    b"oldest",
    b"reorder",
    b"inRandomOrder",
    b"limit",
    b"take",
    b"skip",
    b"offset",
    b"forPage",
    b"distinct",
    b"groupBy",
    b"having",
    b"havingRaw",
    b"withTrashed",
    b"onlyTrashed",
    b"withoutTrashed",
    b"withoutGlobalScope",
    b"withoutGlobalScopes",
    b"with",
    b"without",
    b"lockForUpdate",
];

thread_local! {
    static STARTED: RefCell<HashMap<Span, Word>> = RefCell::new(HashMap::new());
}

fn one_of(name: &[u8], names: &[&[u8]]) -> bool {
    return names
        .iter()
        .any(|wanted| return name.eq_ignore_ascii_case(wanted));
}

fn framework(class: Word) -> bool {
    return class
        .as_bytes()
        .get(..FRAMEWORK.len())
        .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(FRAMEWORK));
}

const fn member<'a>(selector: &ClassLikeMemberSelector<'a>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        _ => None,
    };
}

#[derive(Debug)]
pub(crate) struct PluckRoots {
    pluckable: HashSet<Word>,
}

impl PluckRoots {
    pub(crate) fn new(metadata: &CodebaseMetadata, scoping: &[&str]) -> Self {
        let pluckable = descendants(metadata, MODEL)
            .into_iter()
            .filter(|model| {
                return BUILDING.iter().all(|method| {
                    return metadata
                        .get_declaring_method_class(model.as_bytes(), method)
                        .is_none_or(framework);
                }) && !globally_scoped(metadata, *model, scoping);
            })
            .map(|model| return key(model.as_bytes()))
            .collect();
        return Self { pluckable };
    }
}

fn globally_scoped(metadata: &CodebaseMetadata, model: Word, scoping: &[&str]) -> bool {
    return class_attribute(
        metadata,
        &model.to_string(),
        SCOPED_BY,
        Lookup::ClassesAndTraits,
    )
    .is_some()
        || scoping.iter().any(|holder| {
            return metadata.is_instance_of(model.as_bytes(), holder.as_bytes())
                || metadata.class_uses_trait(model.as_bytes(), holder.as_bytes());
        });
}

impl Provider for PluckRoots {
    fn meta() -> &'static ProviderMeta {
        return &ROOT_META;
    }
}

static ROOT_TARGETS: [MethodTarget; 2] = [
    MethodTarget::any_class(STARTS[0]),
    MethodTarget::any_class(STARTS[1]),
];

impl MethodReturnTypeProvider for PluckRoots {
    fn targets() -> &'static [MethodTarget] {
        return &ROOT_TARGETS;
    }

    fn get_return_type(
        &self,
        _context: &ProviderContext<'_, '_, '_>,
        _class_name: &[u8],
        _method_name: &[u8],
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        let model = key(invocation
            .inner()
            .target
            .get_method_context()?
            .class_like_metadata
            .name
            .as_bytes());
        if self.pluckable.contains(&model) {
            STARTED.with_borrow_mut(|started| {
                started.insert(invocation.span(), model);
            });
        }
        return None;
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Columns {
    Unset,
    Selected(Vec<String>),
}

fn selected(arguments: &ArgumentList<'_>) -> Option<Vec<String>> {
    let mut columns = Vec::new();
    for argument in &arguments.arguments {
        let Argument::Positional(positional) = argument else {
            return None;
        };
        if positional.ellipsis.is_some() {
            return None;
        }
        match positional.value {
            Expression::Array(array) => {
                for element in &array.elements {
                    let ArrayElement::Value(value) = element else {
                        return None;
                    };
                    columns.push(string_literal(value.value)?);
                }
            }
            Expression::LegacyArray(array) => {
                for element in &array.elements {
                    let ArrayElement::Value(value) = element else {
                        return None;
                    };
                    columns.push(string_literal(value.value)?);
                }
            }
            value => columns.push(string_literal(value)?),
        }
    }
    return Some(columns);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Source {
    Real,
    Other,
}

fn source_of(item: &str, table: &str, column: &str) -> Option<Source> {
    let item = item.trim().to_ascii_lowercase();
    let (source, key) = item.find(ALIAS).map_or_else(
        || {
            return (
                item.as_str(),
                item.rsplit(TABLE_SEPARATOR).next().unwrap_or_default(),
            );
        },
        |at| {
            return (
                item.get(..at).unwrap_or_default().trim(),
                item.get(at.saturating_add(ALIAS.len())..)
                    .unwrap_or_default()
                    .trim(),
            );
        },
    );
    let qualified = format!("{table}{TABLE_SEPARATOR}{column}");
    if key == WILDCARD {
        return Some(
            if source == WILDCARD || source == format!("{table}{TABLE_SEPARATOR}{WILDCARD}") {
                Source::Real
            } else {
                Source::Other
            },
        );
    }
    if key != column {
        return None;
    }
    return Some(if source == column || source == qualified {
        Source::Real
    } else {
        Source::Other
    });
}

fn selects_real(columns: &Columns, table: &str, column: &str) -> bool {
    let Columns::Selected(items) = columns else {
        return true;
    };
    let sources: Vec<Source> = items
        .iter()
        .filter_map(|item| return source_of(item, table, column))
        .collect();
    return sources.contains(&Source::Real) && !sources.contains(&Source::Other);
}

#[derive(Debug)]
pub(crate) struct Plucked {
    schema: Schema,
}

impl Provider for Plucked {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

impl Plucked {
    pub(crate) const fn new(schema: Schema) -> Self {
        return Self { schema };
    }

    fn column(
        &self,
        codebase: &CodebaseMetadata,
        model: &TNamedObject,
        table: &str,
        column: &str,
    ) -> Option<TUnion> {
        return match attribute(codebase, model.name, column) {
            Attribute::Typed(typed) => Some(typed),
            Attribute::Unknown => None,
            Attribute::Raw => {
                if !default_connection(codebase, &model.name.to_string()) {
                    return None;
                }
                self.schema
                    .integer_column(table, column)
                    .map(|nullability| {
                        return match nullability {
                            Nullability::NotNull => get_int(),
                            Nullability::Nullable => get_nullable_int(),
                        };
                    })
            }
        };
    }
}

fn exact_builder(union: &TUnion) -> Option<&TNamedObject> {
    let [TAtomic::Object(TObject::Named(builder))] = union.types.as_ref() else {
        return None;
    };
    return builder
        .name
        .as_bytes()
        .eq_ignore_ascii_case(ELOQUENT_BUILDER)
        .then_some(builder);
}

fn builder_model(codebase: &CodebaseMetadata, builder: &TNamedObject) -> Option<TNamedObject> {
    let getter = codebase.get_declaring_method(builder.name.as_bytes(), MODEL_GETTER)?;
    let bound =
        Binding::for_object(codebase, builder.clone()).bind(codebase, declared_return(getter)?);
    let [TAtomic::Object(TObject::Named(model))] = bound.types.as_ref() else {
        return None;
    };
    return codebase
        .is_instance_of(model.name.as_bytes(), MODEL)
        .then(|| return model.clone());
}

fn columns(
    context: &HookContext<'_, '_>,
    model: Word,
    expression: &Expression<'_>,
) -> Option<Columns> {
    match expression.unparenthesized() {
        Expression::Call(Call::StaticMethod(call)) => {
            let started = STARTED.with_borrow(|started| return started.get(&call.span()).copied());
            return (one_of(member(&call.method)?, &STARTS) && started == Some(model))
                .then_some(Columns::Unset);
        }
        Expression::Call(Call::Method(call)) => {
            exact_builder(context.get_expression_type(call.object)?)?;
            let method = member(&call.method)?;
            let before = columns(context, model, call.object)?;
            if one_of(method, &FILTERS) {
                return Some(before);
            }
            if method.eq_ignore_ascii_case(SELECT) {
                return Some(Columns::Selected(selected(&call.argument_list)?));
            }
            if method.eq_ignore_ascii_case(ADD_SELECT) {
                let mut items = match before {
                    Columns::Unset => vec![WILDCARD.to_owned()],
                    Columns::Selected(items) => items,
                };
                items.extend(selected(&call.argument_list)?);
                return Some(Columns::Selected(items));
            }
            return None;
        }
        _ => return None,
    }
}

fn with_values(declared: &TUnion, values: TUnion) -> Option<TUnion> {
    let [TAtomic::Object(TObject::Named(collection))] = declared.types.as_ref() else {
        return None;
    };
    let Some([key, _]) = collection.get_type_parameters() else {
        return None;
    };
    return Some(object_union(object(
        collection.name,
        Some(vec![key.clone(), values]),
    )));
}

fn column_argument<'e, 'arena>(
    arguments: &'e ArgumentList<'arena>,
) -> Option<&'e Expression<'arena>> {
    return arguments
        .arguments
        .iter()
        .enumerate()
        .find_map(|(position, argument)| {
            return match argument {
                Argument::Positional(positional)
                    if position == COLUMN_POSITION && positional.ellipsis.is_none() =>
                {
                    Some(positional.value)
                }
                Argument::Named(named) if named.name.value == COLUMN_NAME => Some(named.value),
                Argument::Positional(_) | Argument::Named(_) => None,
            };
        });
}

impl Plucked {
    fn typed(&self, context: &HookContext<'_, '_>, expression: &Expression<'_>) -> Option<TUnion> {
        let Expression::Call(Call::Method(call)) = expression else {
            return None;
        };
        if !member(&call.method)?.eq_ignore_ascii_case(PLUCK) {
            return None;
        }
        let codebase = context.codebase();
        let builder = exact_builder(context.get_expression_type(call.object)?)?;
        let model = builder_model(codebase, builder)?;
        let model_name = model.name.to_string();
        let table = table_of(codebase, &model_name)?;
        let typed = context.get_expression_type(column_argument(&call.argument_list)?)?;
        if typed.types.len() != 1 {
            return None;
        }
        let [column] = <[String; 1]>::try_from(literal_strings(typed)).ok()?;
        let column = match column.split_once(TABLE_SEPARATOR) {
            Some((qualifier, column)) if qualifier == table => column,
            Some(_) => return None,
            None => column.as_str(),
        };
        if !selects_real(
            &columns(context, key(model.name.as_bytes()), call.object)?,
            &table,
            column,
        ) {
            return None;
        }
        let values = self.column(codebase, &model, &table, column)?;
        let declared =
            declared_return(codebase.get_declaring_method(builder.name.as_bytes(), PLUCK)?)?;
        return with_values(declared, values);
    }
}

impl ExpressionHook for Plucked {
    fn before_expression(
        &self,
        expression: &Expression<'_>,
        _context: &mut HookContext<'_, '_>,
    ) -> HookResult<ExpressionHookResult> {
        if let Expression::Call(Call::StaticMethod(call)) = expression {
            STARTED.with_borrow_mut(|started| {
                started.remove(&call.span());
            });
        }
        return Ok(ExpressionHookResult::Continue);
    }

    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        if let Some(typed) = self.typed(context, expression) {
            context.set_expression_type(expression, typed);
        }
        return Ok(());
    }
}
