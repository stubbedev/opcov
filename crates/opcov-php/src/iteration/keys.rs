use std::cell::{Cell, OnceCell, RefCell};
use std::collections::BTreeMap;
use std::sync::Arc;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Argument, ArgumentList, ArrowFunction, Call, ClassLikeMemberSelector, Closure, Expression,
    Function, FunctionLikeParameterList, Literal, Method, MethodBody, MethodCall,
    PartialApplication, Statement, StaticMethodCall, UnaryPrefixOperator, Variable,
};
use mago_syntax::walker::Walker;
use mago_word::{Word, ascii_lowercase_word};

use super::returns::{Prover, one_of};
use super::{KeyGap, bare, variable};
use crate::analysis::Analyses;
use crate::eloquent::{self, Lookup, class_attribute};
use crate::index::Index;
use crate::inferred::{Subtypes, callees, subtypes};
use crate::laravel::{Attribute, model_attribute};
use crate::schema::{Key, Schema, default_connection, key_of, table_of};
use crate::syntax::{Slot, argument_value, is_this, string_literal};

const FRAMEWORK: &[u8] = b"Illuminate\\Database\\";
const QUERY_BUILDER: &[u8] = b"Illuminate\\Database\\Query\\Builder";
const ELOQUENT_BUILDER: &[u8] = b"Illuminate\\Database\\Eloquent\\Builder";
const DB_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\DB";
const SOFT_DELETES: &[u8] = b"Illuminate\\Database\\Eloquent\\SoftDeletes";
const SCOPED_BY: &str = "Illuminate\\Database\\Eloquent\\Attributes\\ScopedBy";
const TERMINALS: [&[u8]; 5] = [b"get", b"cursor", b"lazy", b"lazyById", b"lazyByIdDesc"];
const NEUTRAL: [&[u8]; 33] = [
    b"select",
    b"addSelect",
    b"selectRaw",
    b"with",
    b"withCount",
    b"withSum",
    b"withAvg",
    b"withMin",
    b"withMax",
    b"withExists",
    b"withAggregate",
    b"without",
    b"withOnly",
    b"orderBy",
    b"orderByDesc",
    b"orderByRaw",
    b"latest",
    b"oldest",
    b"reorder",
    b"inRandomOrder",
    b"distinct",
    b"lockForUpdate",
    b"sharedLock",
    b"useIndex",
    b"forceIndex",
    b"ignoreIndex",
    b"withCasts",
    b"toBase",
    b"setEagerLoads",
    b"withoutEagerLoads",
    b"orderByPivot",
    b"withPivot",
    b"getQuery",
];
const SELECTS: [&[u8]; 2] = [b"select", b"addSelect"];
const INNER_JOINS: [&[u8]; 2] = [b"join", b"joinWhere"];
const OUTER_JOINS: [&[u8]; 12] = [
    b"leftJoin",
    b"rightJoin",
    b"crossJoin",
    b"leftJoinWhere",
    b"rightJoinWhere",
    b"joinSub",
    b"leftJoinSub",
    b"rightJoinSub",
    b"crossJoinSub",
    b"joinLateral",
    b"leftJoinLateral",
    b"straightJoin",
];
const WHERE_IN: &[u8] = b"whereIn";
const WHERE_KEY: &[u8] = b"whereKey";
const WITH_TRASHED: &[u8] = b"withTrashed";
const WITHOUT_GLOBAL_SCOPES: &[u8] = b"withoutGlobalScopes";
const QUERY: &[u8] = b"query";
const TABLE: &[u8] = b"table";
const PLUCK: &[u8] = b"pluck";
const KEEPING: [&[u8]; 2] = [b"unique", b"values"];
const LISTING: [&[u8]; 2] = [b"all", b"toArray"];
const ARRAY_KEEPING: [&[u8]; 2] = [b"array_values", b"array_unique"];
const ARRAY_MAP: &[u8] = b"array_map";
const COLLECT: &[u8] = b"collect";
const INTVAL: &[u8] = b"intval";
const IS_NUMERIC: &[u8] = b"is_numeric";
const ALIAS: &str = " as ";
const DEPTH: usize = 6;
const ILLUMINATE: &[u8] = b"illuminate\\";
const SUPPORT_COLLECTION: &[u8] = b"Illuminate\\Support\\Collection";
const ELOQUENT_COLLECTION: &[u8] = b"Illuminate\\Database\\Eloquent\\Collection";
const SUPPORT_DECLARERS: [&[u8]; 3] = [
    b"Illuminate\\Support\\Collection",
    b"Illuminate\\Support\\Traits\\EnumeratesValues",
    b"Illuminate\\Database\\Eloquent\\Collection",
];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(super) struct Origin {
    table: String,
    column: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Columns {
    Selected(BTreeMap<String, Origin>),
    All(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Rows {
    columns: Result<Columns, KeyGap>,
    model: Option<String>,
    classes: Vec<Word>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Kind {
    Array,
    Collection,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Value {
    Rows(Arc<Rows>),
    Ids {
        origin: Origin,
        kind: Kind,
        classes: Vec<Word>,
    },
    Id(Origin),
    Unknown(Option<KeyGap>),
}

impl Value {
    pub(super) const fn kind(&self) -> Option<Kind> {
        return match self {
            Self::Ids { kind, .. } => Some(*kind),
            Self::Rows(_) | Self::Id(_) | Self::Unknown(_) => None,
        };
    }

    pub(super) fn gap(self) -> Option<KeyGap> {
        return match self {
            Self::Unknown(gap) => gap,
            Self::Rows(_) | Self::Ids { .. } | Self::Id(_) => None,
        };
    }
}

#[derive(Debug, Clone, Default)]
struct Shape {
    model: Option<String>,
    table: Option<String>,
    joins: Vec<String>,
    outer: Option<String>,
    selects: Option<Vec<String>>,
    wheres: Vec<(String, Value)>,
    extra: Option<KeyGap>,
    trashed: bool,
}

pub(super) struct Here<'h, 'arena> {
    pub(super) names: &'h ResolvedNames<'arena>,
    pub(super) artifacts: &'h AnalysisArtifacts,
    pub(super) class: Option<Word>,
    pub(super) bound: &'h dyn Fn(&[u8]) -> Option<Value>,
}

enum Root<'r> {
    This(&'r Shape),
    Query(&'r [u8], &'r Shape),
    None,
}

pub(super) struct Keys<'k> {
    index: &'k Index,
    analyses: &'k Analyses<'k>,
    schema: &'k Schema,
    subtypes: OnceCell<Subtypes>,
    files: BTreeMap<FileId, &'k File>,
    depth: Cell<usize>,
    framework_files: OnceCell<std::collections::BTreeSet<FileId>>,
    proven: RefCell<BTreeMap<Proof, Option<Value>>>,
}

type Proof = (FileId, u32, Origin, bool);

#[derive(Clone, Copy)]
struct Target<'k> {
    class: Option<Word>,
    function: &'k FunctionLikeMetadata,
}

fn named(union: &TUnion) -> Option<&[u8]> {
    let [TAtomic::Object(TObject::Named(object))] = union.types.as_ref() else {
        return None;
    };
    return Some(object.name.as_bytes());
}

const fn member<'a>(selector: &ClassLikeMemberSelector<'a>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        _ => None,
    };
}

fn argument<'e, 'arena>(
    list: &'e ArgumentList<'arena>,
    position: usize,
    name: &str,
) -> Option<&'e Expression<'arena>> {
    return list
        .arguments
        .iter()
        .enumerate()
        .find(|(at, argument)| return Slot::of(*at, argument).binds(position, name, false))
        .map(|(_, argument)| return argument_value(argument));
}

fn selected(arguments: &ArgumentList<'_>) -> Option<Vec<String>> {
    let mut selected = Vec::new();
    for listed in &arguments.arguments {
        match bare(argument_value(listed)) {
            Expression::Array(array) => {
                for element in &array.elements {
                    let mago_syntax::cst::ArrayElement::Value(item) = element else {
                        return None;
                    };
                    selected.push(string_literal(bare(item.value))?);
                }
            }
            other => selected.push(string_literal(other)?),
        }
    }
    return Some(selected);
}

fn plain(list: &ArgumentList<'_>) -> bool {
    return list.arguments.iter().all(|argument| {
        return matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_none());
    });
}

fn framework(class: &[u8]) -> bool {
    return class
        .get(..FRAMEWORK.len())
        .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(FRAMEWORK));
}

fn integer_typed(union: &TUnion) -> bool {
    return !union.types.is_empty()
        && union
            .types
            .iter()
            .all(|atomic| return matches!(atomic, TAtomic::Scalar(TScalar::Integer(_))));
}

fn unqualified<'c>(column: &'c str, table: &str) -> Option<&'c str> {
    return match column.split_once('.') {
        Some((qualifier, name)) => (qualifier == table).then_some(name),
        None => Some(column),
    };
}

struct Located<'ast, 'arena> {
    offset: u32,
    method: Option<&'ast Method<'arena>>,
    function: Option<&'ast Function<'arena>>,
}

struct Locate;

impl<'ast, 'arena> Walker<'ast, 'arena, Located<'ast, 'arena>> for Locate {
    fn walk_in_method(&self, method: &'ast Method<'arena>, found: &mut Located<'ast, 'arena>) {
        if method.span().start.offset == found.offset {
            found.method = Some(method);
        }
    }

    fn walk_in_function(
        &self,
        function: &'ast Function<'arena>,
        found: &mut Located<'ast, 'arena>,
    ) {
        if function.span().start.offset == found.offset {
            found.function = Some(function);
        }
    }
}

struct Body<'b, 'arena> {
    parameters: &'b FunctionLikeParameterList<'arena>,
    statements: &'b [Statement<'arena>],
}

impl<'k> Keys<'k> {
    pub(super) fn new(index: &'k Index, analyses: &'k Analyses<'k>, schema: &'k Schema) -> Self {
        let files = index
            .sources
            .iter()
            .map(|source| return (source.file.file_id(), &source.file))
            .collect();
        return Self {
            index,
            analyses,
            schema,
            subtypes: OnceCell::new(),
            files,
            depth: Cell::new(0),
            framework_files: OnceCell::new(),
            proven: RefCell::new(BTreeMap::new()),
        };
    }

    const fn metadata(&self) -> &'k CodebaseMetadata {
        return &self.index.metadata;
    }

    fn macro_shadows(&self, method: &[u8]) -> bool {
        let name = String::from_utf8_lossy(method);
        let metadata = self.metadata();
        return self
            .index
            .hooks
            .registrations()
            .macros_naming(&name, |mixin| {
                return metadata
                    .get_declaring_method(mixin.as_bytes(), method)
                    .is_some();
            })
            .iter()
            .any(|(holder, _)| {
                return holder.as_deref().is_none_or(|holder| {
                    return [ELOQUENT_BUILDER, QUERY_BUILDER].iter().any(|builder| {
                        return metadata.is_instance_of(holder.as_bytes(), builder)
                            || metadata.is_instance_of(builder, holder.as_bytes());
                    });
                });
            });
    }

    fn with_body<R>(
        &self,
        function: &FunctionLikeMetadata,
        inspect: impl FnOnce(Body<'_, '_>, &ResolvedNames<'_>, &AnalysisArtifacts) -> Option<R>,
    ) -> Option<R> {
        if self.depth.get() >= DEPTH {
            return None;
        }
        let file = self.files.get(&function.span.file_id)?;
        self.depth.set(self.depth.get().saturating_add(1));
        let found = self.analyses.with(file, |program, names, analysed| {
            let artifacts = analysed.ok()?;
            let mut located = Located {
                offset: function.span.start.offset,
                method: None,
                function: None,
            };
            Locate.walk_program(program, &mut located);
            let body = match (located.method, located.function) {
                (Some(method), _) => {
                    let MethodBody::Concrete(block) = &method.body else {
                        return None;
                    };
                    Body {
                        parameters: &method.parameter_list,
                        statements: block.statements.as_slice(),
                    }
                }
                (None, Some(function)) => Body {
                    parameters: &function.parameter_list,
                    statements: function.body.statements.as_slice(),
                },
                (None, None) => return None,
            };
            return inspect(body, names, artifacts);
        });
        self.depth.set(self.depth.get().saturating_sub(1));
        return found;
    }

    fn method_of(&self, class: &[u8], method: &[u8]) -> Option<Target<'k>> {
        let metadata = self.metadata();
        return Some(Target {
            class: Some(metadata.get_declaring_method_class(class, method)?),
            function: metadata.get_declaring_method(class, method)?,
        });
    }

    fn static_target(
        &self,
        here: &Here<'_, '_>,
        call: &StaticMethodCall<'_>,
    ) -> Option<Target<'k>> {
        let method = member(&call.method)?;
        let class = match call.class {
            Expression::Self_(_) => here.class?.to_string(),
            Expression::Identifier(identifier) => {
                String::from_utf8_lossy(here.names.get(identifier)).into_owned()
            }
            _ => return None,
        };
        return self.method_of(class.as_bytes(), method);
    }

    fn this_target(&self, here: &Here<'_, '_>, method: &[u8]) -> Option<Target<'k>> {
        let class = here.class?;
        let ids = callees(
            self.metadata(),
            self.subtypes
                .get_or_init(|| return subtypes(self.metadata())),
            class,
            ascii_lowercase_word(method),
        )?;
        let [only] = ids.into_iter().collect::<Vec<_>>().try_into().ok()?;
        let function = self.metadata().function_likes.get(&only)?;
        return Some(Target {
            class: Some(only.0),
            function,
        });
    }

    fn function_name(function: &FunctionLikeMetadata) -> String {
        return function.original_name.to_string();
    }

    fn target_name(&self, target: Target<'_>) -> String {
        let method = Self::function_name(target.function);
        return target
            .class
            .and_then(|class| return self.metadata().class_likes.get(&class))
            .map_or_else(
                || return method.clone(),
                |class| return format!("{}::{method}", class.original_name),
            );
    }

    fn helper(&self, target: Target<'_>, arguments: &[Value]) -> Value {
        let function = target.function;
        let named = self.target_name(target);
        let unproven = || {
            return Value::Unknown(Some(KeyGap::Helper {
                function: named.clone(),
            }));
        };
        let Some((position, origin, element)) =
            arguments.iter().enumerate().find_map(|(position, value)| {
                return match value {
                    Value::Ids { origin, .. } => Some((position, origin.clone(), false)),
                    Value::Id(origin) => Some((position, origin.clone(), true)),
                    Value::Rows(_) | Value::Unknown(_) => None,
                };
            })
        else {
            return arguments
                .iter()
                .find_map(|value| return value.clone().gap())
                .map_or(Value::Unknown(None), |gap| return Value::Unknown(Some(gap)));
        };
        let identity = (
            function.span.file_id,
            function.span.start.offset,
            origin.clone(),
            element,
        );
        if let Some(cached) = self.proven.borrow().get(&identity) {
            return cached.clone().unwrap_or_else(unproven);
        }
        self.proven.borrow_mut().insert(identity.clone(), None);
        let class = target.class;
        let argument = arguments.get(position).cloned();
        let result = self.with_body(function, |body, names, artifacts| {
            let parameter = body.parameters.parameters.get(position)?;
            if parameter.ampersand.is_some() || parameter.ellipsis.is_some() {
                return None;
            }
            let name = parameter.variable.name.to_vec();
            let argument = argument?;
            let locals: RefCell<BTreeMap<Vec<u8>, Value>> =
                RefCell::new(BTreeMap::from([(name, argument)]));
            let bound = |variable: &[u8]| return locals.borrow().get(variable).cloned();
            let here = Here {
                names,
                artifacts,
                class,
                bound: &bound,
            };
            let mut returned: Option<Value> = None;
            for statement in body.statements {
                match statement {
                    Statement::Return(returning) => {
                        let value = self.value(&here, returning.value?);
                        if !matches!(value, Value::Ids { .. } | Value::Id(_)) {
                            return None;
                        }
                        if returned
                            .as_ref()
                            .is_some_and(|earlier| return *earlier != value)
                        {
                            return None;
                        }
                        returned = Some(value);
                    }
                    Statement::Expression(expression) => {
                        let Expression::Assignment(assignment) = bare(expression.expression) else {
                            return None;
                        };
                        let target = variable(assignment.lhs)?;
                        if !assignment.operator.is_assign() {
                            return None;
                        }
                        let value = self.value(&here, assignment.rhs);
                        locals.borrow_mut().insert(target.to_vec(), value);
                    }
                    _ => return None,
                }
            }
            return returned;
        });
        let proven = result.filter(|value| {
            return match value {
                Value::Ids {
                    origin: returned, ..
                }
                | Value::Id(returned) => *returned == origin,
                Value::Rows(_) | Value::Unknown(_) => false,
            };
        });
        self.proven.borrow_mut().insert(identity, proven.clone());
        return proven.unwrap_or_else(|| {
            return self
                .referenced(&origin)
                .err()
                .map_or_else(unproven, |gap| return Value::Unknown(Some(gap)));
        });
    }

    fn element(&self, here: &Here<'_, '_>, callback: &Expression<'_>, origin: &Origin) -> bool {
        let id = Value::Id(origin.clone());
        return match bare(callback) {
            Expression::Literal(Literal::String(_)) => {
                string_literal(bare(callback)).is_some_and(|name| {
                    return name.as_bytes().eq_ignore_ascii_case(INTVAL)
                        && self.schema.integer(&origin.table, &origin.column);
                })
            }
            Expression::PartialApplication(PartialApplication::Function(partial)) => {
                matches!(partial.function, Expression::Identifier(identifier) if identifier.value().eq_ignore_ascii_case(INTVAL))
                    && self.schema.integer(&origin.table, &origin.column)
            }
            Expression::ArrowFunction(arrow) => {
                self.lambda(here, &arrow.parameter_list, &LambdaBody::Arrow(arrow), &id)
            }
            Expression::Closure(closure) => self.lambda(
                here,
                &closure.parameter_list,
                &LambdaBody::Closure(closure),
                &id,
            ),
            _ => false,
        };
    }

    fn lambda(
        &self,
        here: &Here<'_, '_>,
        parameters: &FunctionLikeParameterList<'_>,
        body: &LambdaBody<'_, '_>,
        id: &Value,
    ) -> bool {
        let Some(parameter) = parameters.parameters.first() else {
            return false;
        };
        if parameter.ampersand.is_some() || parameter.ellipsis.is_some() {
            return false;
        }
        let name = parameter.variable.name;
        let outer = here.bound;
        let bound = |variable: &[u8]| {
            if variable == name {
                return Some(id.clone());
            }
            return outer(variable);
        };
        let inner = Here {
            names: here.names,
            artifacts: here.artifacts,
            class: here.class,
            bound: &bound,
        };
        let returned = match *body {
            LambdaBody::Arrow(arrow) => arrow.expression,
            LambdaBody::Closure(closure) => {
                let [Statement::Return(returning)] = closure.body.statements.as_slice() else {
                    return false;
                };
                let Some(value) = returning.value else {
                    return false;
                };
                value
            }
        };
        return self.value(&inner, returned) == *id;
    }

    fn value(&self, here: &Here<'_, '_>, expression: &Expression<'_>) -> Value {
        let expression = bare(expression);
        return match expression {
            Expression::Variable(Variable::Direct(direct)) => {
                (here.bound)(direct.name).unwrap_or(Value::Unknown(None))
            }
            Expression::UnaryPrefix(unary) => match unary.operator {
                UnaryPrefixOperator::IntCast(..) | UnaryPrefixOperator::IntegerCast(..) => {
                    match self.value(here, unary.operand) {
                        Value::Id(origin) if self.schema.integer(&origin.table, &origin.column) => {
                            Value::Id(origin)
                        }
                        _ => Value::Unknown(None),
                    }
                }
                UnaryPrefixOperator::ArrayCast(..) => match self.value(here, unary.operand) {
                    array @ Value::Ids {
                        kind: Kind::Array, ..
                    } => array,
                    _ => Value::Unknown(None),
                },
                _ => Value::Unknown(None),
            },
            Expression::Conditional(conditional) => {
                let Some(then) = conditional.then else {
                    return Value::Unknown(None);
                };
                let Expression::Call(Call::Function(test)) = bare(conditional.condition) else {
                    return Value::Unknown(None);
                };
                let numeric = matches!(test.function, Expression::Identifier(identifier) if identifier.value().eq_ignore_ascii_case(IS_NUMERIC));
                let [checked] = test.argument_list.arguments.as_slice() else {
                    return Value::Unknown(None);
                };
                match (numeric, self.value(here, argument_value(checked))) {
                    (true, Value::Id(origin))
                        if self.schema.integer(&origin.table, &origin.column) =>
                    {
                        self.value(here, then)
                    }
                    _ => Value::Unknown(None),
                }
            }
            Expression::Call(Call::Function(call)) => self.function_value(here, call),
            Expression::Call(Call::StaticMethod(call)) => {
                let arguments: Vec<Value> = call
                    .argument_list
                    .arguments
                    .iter()
                    .map(|argument| return self.value(here, argument_value(argument)))
                    .collect();
                match self.static_target(here, call) {
                    Some(target) if plain(&call.argument_list) => self.helper(target, &arguments),
                    _ => Value::Unknown(None),
                }
            }
            Expression::Call(Call::Method(call)) => self.method_value(here, call),
            _ => Value::Unknown(None),
        };
    }

    fn function_value(
        &self,
        here: &Here<'_, '_>,
        call: &mago_syntax::cst::FunctionCall<'_>,
    ) -> Value {
        let Expression::Identifier(identifier) = call.function else {
            return Value::Unknown(None);
        };
        if !plain(&call.argument_list) {
            return Value::Unknown(None);
        }
        let resolved = here.names.get(identifier);
        let name = [resolved, identifier.value()]
            .into_iter()
            .find(|candidate| return self.metadata().get_function(candidate).is_some())
            .unwrap_or_else(|| return identifier.value());
        let arguments: Vec<&Expression<'_>> = call
            .argument_list
            .arguments
            .iter()
            .map(argument_value)
            .collect();
        let builtin = name.strip_prefix(b"\\").unwrap_or(name);
        if one_of(builtin, &ARRAY_KEEPING) {
            let [listed] = arguments.as_slice() else {
                return Value::Unknown(None);
            };
            return match self.value(here, listed) {
                array @ Value::Ids {
                    kind: Kind::Array, ..
                } => array,
                other => Value::Unknown(other.gap()),
            };
        }
        if builtin.eq_ignore_ascii_case(ARRAY_MAP) {
            let [callback, listed] = arguments.as_slice() else {
                return Value::Unknown(None);
            };
            return match self.value(here, listed) {
                Value::Ids {
                    origin,
                    kind: Kind::Array,
                    ..
                } if self.element(here, callback, &origin) => Value::Ids {
                    origin,
                    kind: Kind::Array,
                    classes: Vec::new(),
                },
                other => Value::Unknown(other.gap()),
            };
        }
        if builtin.eq_ignore_ascii_case(INTVAL) {
            let [single] = arguments.as_slice() else {
                return Value::Unknown(None);
            };
            return match self.value(here, single) {
                Value::Id(origin) if self.schema.integer(&origin.table, &origin.column) => {
                    Value::Id(origin)
                }
                _ => Value::Unknown(None),
            };
        }
        if builtin.eq_ignore_ascii_case(COLLECT) && self.laravel_collect() {
            let [single] = arguments.as_slice() else {
                return Value::Unknown(None);
            };
            return match self.value(here, single) {
                Value::Ids {
                    origin,
                    kind: Kind::Array,
                    ..
                } => Value::Ids {
                    origin,
                    kind: Kind::Collection,
                    classes: vec![mago_word::word(SUPPORT_COLLECTION)],
                },
                other => Value::Unknown(other.gap()),
            };
        }
        let Some(function) = self.metadata().get_function(name) else {
            return Value::Unknown(None);
        };
        let values: Vec<Value> = arguments
            .iter()
            .map(|argument| return self.value(here, argument))
            .collect();
        return self.helper(
            Target {
                class: None,
                function,
            },
            &values,
        );
    }

    fn laravel_collect(&self) -> bool {
        return self
            .metadata()
            .get_function(COLLECT)
            .is_some_and(|function| {
                return function
                    .return_type_metadata
                    .as_ref()
                    .and_then(|returned| return named(&returned.type_union))
                    .is_some_and(|class| return class.eq_ignore_ascii_case(SUPPORT_COLLECTION));
            });
    }

    fn framework_function(&self, function: &FunctionLikeMetadata) -> bool {
        let files = self.framework_files.get_or_init(|| {
            return self
                .metadata()
                .class_likes
                .values()
                .filter(|class| {
                    return framework(class.name.as_bytes())
                        || class.name.as_bytes().starts_with(ILLUMINATE);
                })
                .map(|class| return class.span.file_id)
                .collect();
        });
        return files.contains(&function.span.file_id);
    }

    fn collection_method(
        &self,
        here: &Here<'_, '_>,
        object: &Expression<'_>,
        classes: &[Word],
        method: &[u8],
    ) -> bool {
        let prover = Prover::new(self.metadata(), here.names, here.artifacts);
        if !classes.is_empty() {
            return classes.iter().all(|class| {
                return prover.trusted_class(class.as_bytes())
                    && self
                        .metadata()
                        .get_declaring_method_class(class.as_bytes(), method)
                        .is_some_and(|declaring| {
                            return one_of(declaring.as_bytes(), &SUPPORT_DECLARERS);
                        });
            });
        }
        return here
            .artifacts
            .get_expression_type(object)
            .is_some_and(|union| {
                return prover.trusted(union) && prover.keeps_framework(union, method);
            });
    }

    fn method_value(&self, here: &Here<'_, '_>, call: &MethodCall<'_>) -> Value {
        let Some(method) = member(&call.method) else {
            return Value::Unknown(None);
        };
        if is_this(call.object) {
            let arguments: Vec<Value> = call
                .argument_list
                .arguments
                .iter()
                .map(|argument| return self.value(here, argument_value(argument)))
                .collect();
            return match self.this_target(here, method) {
                Some(target) if plain(&call.argument_list) => self.helper(target, &arguments),
                _ => Value::Unknown(None),
            };
        }
        let object = self.value(here, call.object);
        if let Value::Rows(rows) = &object {
            if !method.eq_ignore_ascii_case(PLUCK)
                || !self.collection_method(here, call.object, &rows.classes, PLUCK)
            {
                return Value::Unknown(None);
            }
            let [key] = call.argument_list.arguments.as_slice() else {
                return Value::Unknown(None);
            };
            let Some(key) = string_literal(bare(argument_value(key))) else {
                return Value::Unknown(None);
            };
            return self.plucked(rows, &key);
        }
        let Value::Ids {
            origin,
            kind: Kind::Collection,
            classes,
        } = object
        else {
            return Value::Unknown(object.gap());
        };
        if !call.argument_list.arguments.is_empty()
            || !self.collection_method(here, call.object, &classes, method)
        {
            return Value::Unknown(None);
        }
        if one_of(method, &KEEPING) {
            return Value::Ids {
                origin,
                kind: Kind::Collection,
                classes,
            };
        }
        if one_of(method, &LISTING) {
            return Value::Ids {
                origin,
                kind: Kind::Array,
                classes: Vec::new(),
            };
        }
        return Value::Unknown(None);
    }

    fn plucked(&self, rows: &Rows, key: &str) -> Value {
        let origin = match &rows.columns {
            Err(gap) => return Value::Unknown(Some(gap.clone())),
            Ok(Columns::All(table)) => Origin {
                table: table.clone(),
                column: key.to_owned(),
            },
            Ok(Columns::Selected(selected)) => match selected.get(key) {
                Some(origin) => origin.clone(),
                None => {
                    return Value::Unknown(Some(KeyGap::Selected {
                        key: key.to_owned(),
                    }));
                }
            },
        };
        if let Some(model) = &rows.model {
            let raw = self
                .metadata()
                .get_class_like(model.as_bytes())
                .map(|class| return model_attribute(self.metadata(), class.original_name, key));
            let kept = match raw {
                Some(Attribute::Raw) => true,
                Some(Attribute::Typed(union)) => {
                    integer_typed(&union) && self.schema.integer(&origin.table, &origin.column)
                }
                Some(Attribute::Unknown) | None => false,
            };
            if !kept {
                return Value::Unknown(Some(KeyGap::Attribute {
                    model: model.clone(),
                    key: key.to_owned(),
                }));
            }
        }
        let classes = rows
            .classes
            .iter()
            .map(|class| {
                let base = self
                    .metadata()
                    .get_declaring_method_class(class.as_bytes(), PLUCK)
                    .is_some_and(|declaring| {
                        return declaring
                            .as_bytes()
                            .eq_ignore_ascii_case(ELOQUENT_COLLECTION);
                    });
                return if base {
                    mago_word::word(SUPPORT_COLLECTION)
                } else {
                    *class
                };
            })
            .collect();
        return Value::Ids {
            origin,
            kind: Kind::Collection,
            classes,
        };
    }

    fn model_root(&self, class: &[u8]) -> Option<Shape> {
        let metadata = self.metadata();
        if !metadata.is_instance_of(class, eloquent::MODEL.as_bytes()) {
            return None;
        }
        let model = metadata.get_class_like(class)?.original_name.to_string();
        let table = table_of(metadata, &model);
        return Some(Shape {
            model: Some(model),
            table,
            ..Shape::default()
        });
    }

    fn shape(
        &self,
        here: &Here<'_, '_>,
        expression: &Expression<'_>,
        root: &Root<'_>,
    ) -> Result<Shape, KeyGap> {
        let expression = bare(expression);
        return match expression {
            Expression::Variable(Variable::Direct(direct)) => match root {
                Root::This(shape) if direct.name == b"$this" => Ok((*shape).clone()),
                Root::Query(name, shape) if direct.name == *name => Ok((*shape).clone()),
                Root::This(_) | Root::Query(..) | Root::None => Err(KeyGap::Followed {
                    method: String::from_utf8_lossy(direct.name).into_owned(),
                }),
            },
            Expression::Call(Call::StaticMethod(call)) => self.static_shape(here, call),
            Expression::Call(Call::Method(call)) => {
                let method = member(&call.method).ok_or_else(|| {
                    return KeyGap::Followed {
                        method: String::new(),
                    };
                })?;
                if is_this(call.object) && !matches!(root, Root::This(_)) {
                    let target = self.this_target(here, method).ok_or_else(|| {
                        return KeyGap::Followed {
                            method: String::from_utf8_lossy(method).into_owned(),
                        };
                    })?;
                    return self.followed(here, target, &call.argument_list, None);
                }
                let shape = self.shape(here, call.object, root)?;
                self.applied(here, shape, call)
            }
            _ => Err(KeyGap::Followed {
                method: String::new(),
            }),
        };
    }

    fn static_shape(
        &self,
        here: &Here<'_, '_>,
        call: &StaticMethodCall<'_>,
    ) -> Result<Shape, KeyGap> {
        let method = member(&call.method).unwrap_or_default();
        let unfollowed = || {
            return KeyGap::Followed {
                method: String::from_utf8_lossy(method).into_owned(),
            };
        };
        let Expression::Identifier(identifier) = call.class else {
            return Err(unfollowed());
        };
        let class = here.names.get(identifier);
        let metadata = self.metadata();
        if metadata.is_instance_of(class, DB_FACADE) {
            if !method.eq_ignore_ascii_case(TABLE) {
                return Err(unfollowed());
            }
            let table = argument(&call.argument_list, 0, "table")
                .and_then(|table| return string_literal(bare(table)))
                .ok_or_else(unfollowed)?;
            return Ok(Shape {
                table: Some(table),
                ..Shape::default()
            });
        }
        let Some(shape) = self.model_root(class) else {
            let target = self.static_target(here, call).ok_or_else(unfollowed)?;
            return self.followed(here, target, &call.argument_list, None);
        };
        let declared = metadata.get_declaring_method(class, method);
        if declared.is_some_and(|function| return !self.framework_function(function)) {
            let target = self.static_target(here, call).ok_or_else(unfollowed)?;
            return self.followed(here, target, &call.argument_list, None);
        }
        if method.eq_ignore_ascii_case(QUERY) {
            return if declared.is_some() {
                Ok(shape)
            } else {
                Err(unfollowed())
            };
        }
        return self.call_on(here, shape, method, &call.argument_list, class);
    }

    fn applied(
        &self,
        here: &Here<'_, '_>,
        shape: Shape,
        call: &MethodCall<'_>,
    ) -> Result<Shape, KeyGap> {
        let method = member(&call.method).ok_or_else(|| {
            return KeyGap::Followed {
                method: String::new(),
            };
        })?;
        let receiver = here
            .artifacts
            .get_expression_type(call.object)
            .and_then(named)
            .map(<[u8]>::to_vec)
            .ok_or_else(|| {
                return KeyGap::Followed {
                    method: String::from_utf8_lossy(method).into_owned(),
                };
            })?;
        return self.call_on(here, shape, method, &call.argument_list, &receiver);
    }

    fn call_on(
        &self,
        here: &Here<'_, '_>,
        mut shape: Shape,
        method: &[u8],
        arguments: &ArgumentList<'_>,
        receiver: &[u8],
    ) -> Result<Shape, KeyGap> {
        let metadata = self.metadata();
        let written = String::from_utf8_lossy(method).into_owned();
        let unfollowed = || {
            return KeyGap::Followed {
                method: written.clone(),
            };
        };
        if method.eq_ignore_ascii_case(WITH_TRASHED)
            && arguments.arguments.is_empty()
            && shape.model.as_deref().is_some_and(|model| {
                return metadata.class_uses_trait(model.as_bytes(), SOFT_DELETES);
            })
        {
            shape.trashed = true;
            return Ok(shape);
        }
        let builder = if metadata.is_instance_of(receiver, eloquent::MODEL.as_bytes()) {
            ELOQUENT_BUILDER.to_vec()
        } else {
            receiver.to_vec()
        };
        if let Some(user) = self.user_method(here, &shape, &builder, method, arguments) {
            return user;
        }
        if !plain(arguments) {
            return Err(unfollowed());
        }
        if one_of(method, &SELECTS) {
            let selected = selected(arguments).ok_or_else(unfollowed)?;
            let replaced = method.eq_ignore_ascii_case(SELECTS[0]);
            let mut existing = if replaced {
                Vec::new()
            } else {
                shape.selects.take().unwrap_or_default()
            };
            existing.extend(selected);
            shape.selects = Some(existing);
            return Ok(shape);
        }
        if one_of(method, &NEUTRAL) {
            return Ok(shape);
        }
        if one_of(method, &INNER_JOINS) {
            let table = argument(arguments, 0, "table")
                .and_then(|table| return string_literal(bare(table)))
                .ok_or_else(unfollowed)?;
            shape.joins.push(table);
            return Ok(shape);
        }
        if one_of(method, &OUTER_JOINS) {
            shape.outer.get_or_insert_with(|| return written.clone());
            return Ok(shape);
        }
        if method.eq_ignore_ascii_case(WHERE_IN) && arguments.arguments.len() == 2 {
            let column = argument(arguments, 0, "column")
                .and_then(|column| return string_literal(bare(column)))
                .ok_or_else(unfollowed)?;
            let values = argument(arguments, 1, "values").map_or(Value::Unknown(None), |values| {
                return self.value(here, values);
            });
            shape.wheres.push((column, values));
            return Ok(shape);
        }
        if method.eq_ignore_ascii_case(WHERE_KEY) && arguments.arguments.len() == 1 {
            let key = shape
                .model
                .as_deref()
                .and_then(|model| return key_of(metadata, model))
                .ok_or_else(unfollowed)?;
            let values = argument(arguments, 0, "id").map_or(Value::Unknown(None), |values| {
                return self.value(here, values);
            });
            shape.wheres.push((key, values));
            return Ok(shape);
        }
        if method.eq_ignore_ascii_case(WITH_TRASHED) && arguments.arguments.is_empty() {
            shape.trashed = true;
            return Ok(shape);
        }
        if method.eq_ignore_ascii_case(WITHOUT_GLOBAL_SCOPES) && arguments.arguments.is_empty() {
            shape.trashed = true;
            return Ok(shape);
        }
        shape
            .extra
            .get_or_insert(KeyGap::Constraint { method: written });
        return Ok(shape);
    }

    fn user_method(
        &self,
        here: &Here<'_, '_>,
        shape: &Shape,
        builder: &[u8],
        method: &[u8],
        arguments: &ArgumentList<'_>,
    ) -> Option<Result<Shape, KeyGap>> {
        let metadata = self.metadata();
        let unfollowed = || {
            return KeyGap::Followed {
                method: String::from_utf8_lossy(method).into_owned(),
            };
        };
        return match metadata.get_declaring_method_class(builder, method) {
            Some(declaring) if framework(declaring.as_bytes()) => None,
            Some(_) => Some(
                self.method_of(builder, method)
                    .ok_or_else(unfollowed)
                    .and_then(|target| {
                        return self.followed(here, target, arguments, Some(Root::This(shape)));
                    }),
            ),
            None => {
                if self.macro_shadows(method) {
                    return Some(Err(unfollowed()));
                }
                if let Some(model) = &shape.model
                    && let Some(scope) = self.scope_of(model, method)
                {
                    return Some(self.scoped(here, scope, arguments, shape));
                }
                metadata
                    .get_declaring_method_class(QUERY_BUILDER, method)
                    .is_none()
                    .then(|| return Err(unfollowed()))
            }
        };
    }

    fn scope_of(&self, model: &str, method: &[u8]) -> Option<Target<'k>> {
        let class = self.metadata().get_class_like(model.as_bytes())?;
        let mut ids: Vec<_> = class.declaring_method_ids.values().collect();
        ids.sort_by_key(|id| return (id.get_class_name(), id.get_method_name()));
        return ids.into_iter().find_map(|id| {
            let function = self.metadata().get_method_by_id(id)?;
            let scope = eloquent::scope(function)?;
            return scope
                .name
                .as_bytes()
                .eq_ignore_ascii_case(method)
                .then_some(Target {
                    class: Some(id.get_class_name()),
                    function,
                });
        });
    }

    fn arguments(&self, here: &Here<'_, '_>, arguments: &ArgumentList<'_>) -> Vec<Value> {
        return arguments
            .arguments
            .iter()
            .map(|argument| return self.value(here, argument_value(argument)))
            .collect();
    }

    fn followed(
        &self,
        here: &Here<'_, '_>,
        target: Target<'_>,
        arguments: &ArgumentList<'_>,
        root: Option<Root<'_>>,
    ) -> Result<Shape, KeyGap> {
        let function = target.function;
        let unfollowed = || {
            return KeyGap::Followed {
                method: Self::function_name(function),
            };
        };
        if !plain(arguments) {
            return Err(unfollowed());
        }
        let values = self.arguments(here, arguments);
        let class = target.class;
        let root = root.unwrap_or(Root::None);
        return self
            .with_body(function, |body, names, artifacts| {
                let locals: BTreeMap<Vec<u8>, Value> = body
                    .parameters
                    .parameters
                    .iter()
                    .zip(values)
                    .map(|(parameter, value)| return (parameter.variable.name.to_vec(), value))
                    .collect();
                let bound = |name: &[u8]| return locals.get(name).cloned();
                let inner = Here {
                    names,
                    artifacts,
                    class,
                    bound: &bound,
                };
                let [Statement::Return(returning)] = body.statements else {
                    return Some(Err(unfollowed()));
                };
                return Some(self.shape(&inner, returning.value?, &root));
            })
            .unwrap_or_else(|| return Err(unfollowed()));
    }

    fn scoped(
        &self,
        here: &Here<'_, '_>,
        target: Target<'_>,
        arguments: &ArgumentList<'_>,
        shape: &Shape,
    ) -> Result<Shape, KeyGap> {
        let scope = target.function;
        let unfollowed = || {
            return KeyGap::Followed {
                method: Self::function_name(scope),
            };
        };
        if !plain(arguments) {
            return Err(unfollowed());
        }
        let values = self.arguments(here, arguments);
        let class = target.class;
        return self
            .with_body(scope, |body, names, artifacts| {
                let mut parameters = body.parameters.parameters.iter();
                let query = parameters.next()?.variable.name;
                let locals: BTreeMap<Vec<u8>, Value> = parameters
                    .zip(values)
                    .map(|(parameter, value)| return (parameter.variable.name.to_vec(), value))
                    .collect();
                let bound = |name: &[u8]| return locals.get(name).cloned();
                let inner = Here {
                    names,
                    artifacts,
                    class,
                    bound: &bound,
                };
                let mut current = shape.clone();
                for statement in body.statements {
                    let applied = match statement {
                        Statement::Expression(expression) => expression.expression,
                        Statement::Return(returning) => match returning.value {
                            Some(value) => value,
                            None => continue,
                        },
                        _ => return Some(Err(unfollowed())),
                    };
                    current = match self.shape(&inner, applied, &Root::Query(query, &current)) {
                        Ok(next) => next,
                        Err(gap) => return Some(Err(gap)),
                    };
                }
                return Some(Ok(current));
            })
            .unwrap_or_else(|| return Err(unfollowed()));
    }

    fn rows(&self, here: &Here<'_, '_>, receiver: &Expression<'_>, classes: Vec<Word>) -> Rows {
        let shape = self.shape(here, receiver, &Root::None);
        let model = shape
            .as_ref()
            .ok()
            .and_then(|shape| return shape.model.clone());
        return Rows {
            columns: shape.and_then(|shape| return self.columns(&shape)),
            model,
            classes,
        };
    }

    fn columns(&self, shape: &Shape) -> Result<Columns, KeyGap> {
        if let Some(outer) = &shape.outer {
            return Err(KeyGap::OuterJoin {
                method: outer.clone(),
            });
        }
        if let Some(model) = &shape.model
            && !default_connection(self.metadata(), model)
        {
            return Err(KeyGap::Connection {
                model: model.clone(),
            });
        }
        let base = shape.table.clone().ok_or_else(|| {
            return KeyGap::Table {
                model: shape.model.clone().unwrap_or_default(),
            };
        })?;
        let Some(selects) = &shape.selects else {
            if shape.joins.is_empty() {
                return Ok(Columns::All(base));
            }
            return Err(KeyGap::Selected {
                key: String::from("*"),
            });
        };
        let mut selected = BTreeMap::new();
        for select in selects {
            let (column, alias) = select.to_ascii_lowercase().find(ALIAS).map_or_else(
                || {
                    return (
                        select.trim(),
                        select.rsplit('.').next().unwrap_or(select).trim(),
                    );
                },
                |at| {
                    return (
                        select.get(..at).unwrap_or_default().trim(),
                        select
                            .get(at.saturating_add(ALIAS.len())..)
                            .unwrap_or_default()
                            .trim(),
                    );
                },
            );
            let origin = match column.split_once('.') {
                Some((table, name))
                    if table == base || shape.joins.iter().any(|joined| return joined == table) =>
                {
                    Origin {
                        table: table.to_owned(),
                        column: name.to_owned(),
                    }
                }
                None if shape.joins.is_empty() => Origin {
                    table: base.clone(),
                    column: column.to_owned(),
                },
                Some(_) | None => continue,
            };
            if origin.column == "*" {
                continue;
            }
            selected.insert(alias.to_owned(), origin);
        }
        return Ok(Columns::Selected(selected));
    }

    fn referenced(&self, origin: &Origin) -> Result<crate::schema::Reference, KeyGap> {
        return match self.schema.key(&origin.table, &origin.column) {
            Key::Found { reference, .. } => Ok(reference),
            Key::Missing => Err(KeyGap::NoForeignKey {
                table: origin.table.clone(),
                column: origin.column.clone(),
            }),
            Key::Nullable => Err(KeyGap::Nullable {
                table: origin.table.clone(),
                column: origin.column.clone(),
            }),
            Key::NoTable => Err(KeyGap::NoTable {
                table: origin.table.clone(),
            }),
            Key::NoColumn => Err(KeyGap::NoColumn {
                table: origin.table.clone(),
                column: origin.column.clone(),
            }),
            Key::Lost(lost) => Err(KeyGap::Schema {
                table: origin.table.clone(),
                column: origin.column.clone(),
                path: lost.path,
                line: lost.line,
            }),
        };
    }

    fn scoped_model(&self, model: &str) -> bool {
        let metadata = self.metadata();
        if class_attribute(metadata, model, SCOPED_BY, Lookup::ClassesAndTraits).is_some() {
            return true;
        }
        return self.index.hooks.models().holders().any(|holder| {
            return metadata.is_instance_of(model.as_bytes(), holder.as_bytes())
                || metadata.class_uses_trait(model.as_bytes(), holder.as_bytes());
        });
    }

    pub(super) fn terminal(method: &[u8]) -> bool {
        return one_of(method, &TERMINALS);
    }

    fn query(&self, here: &Here<'_, '_>, call: &MethodCall<'_>) -> Result<(), KeyGap> {
        let shape = self.shape(here, call.object, &Root::None)?;
        let metadata = self.metadata();
        if let Some(join) = shape
            .outer
            .clone()
            .or_else(|| return shape.joins.first().cloned())
        {
            return Err(KeyGap::Join { table: join });
        }
        if let Some(extra) = shape.extra {
            return Err(extra);
        }
        if let Some(model) = &shape.model {
            if !default_connection(metadata, model) {
                return Err(KeyGap::Connection {
                    model: model.clone(),
                });
            }
            if self.scoped_model(model) {
                return Err(KeyGap::GlobalScope {
                    model: model.clone(),
                });
            }
            if !shape.trashed && metadata.class_uses_trait(model.as_bytes(), SOFT_DELETES) {
                return Err(KeyGap::SoftDeletes {
                    model: model.clone(),
                });
            }
        }
        let table = shape.table.clone().ok_or_else(|| {
            return KeyGap::Table {
                model: shape.model.clone().unwrap_or_default(),
            };
        })?;
        let [(column, values)] = shape.wheres.as_slice() else {
            return Err(KeyGap::NoWhereIn);
        };
        let origin = match values {
            Value::Ids { origin, .. } => origin,
            other => return Err(other.clone().gap().unwrap_or(KeyGap::Values)),
        };
        let reference = self.referenced(origin)?;
        let queried = unqualified(column, &table);
        if reference.table != table || queried != Some(reference.column.as_str()) {
            return Err(KeyGap::References {
                table: origin.table.clone(),
                column: origin.column.clone(),
                references: format!("{}.{}", reference.table, reference.column),
                queried: format!("{table}.{}", queried.unwrap_or(column)),
            });
        }
        return Ok(());
    }
}

pub(super) trait Evaluate {
    fn evaluated(&self, here: &Here<'_, '_>, expression: &Expression<'_>) -> Value;
    fn found(&self, here: &Here<'_, '_>, call: &MethodCall<'_>) -> Result<(), KeyGap>;
    fn chunked(&self, here: &Here<'_, '_>, receiver: &Expression<'_>, classes: Vec<Word>) -> Rows;
}

impl Evaluate for Keys<'_> {
    fn evaluated(&self, here: &Here<'_, '_>, expression: &Expression<'_>) -> Value {
        return self.value(here, expression);
    }

    fn found(&self, here: &Here<'_, '_>, call: &MethodCall<'_>) -> Result<(), KeyGap> {
        return self.query(here, call);
    }

    fn chunked(&self, here: &Here<'_, '_>, receiver: &Expression<'_>, classes: Vec<Word>) -> Rows {
        return self.rows(here, receiver, classes);
    }
}

enum LambdaBody<'l, 'arena> {
    Arrow(&'l ArrowFunction<'arena>),
    Closure(&'l Closure<'arena>),
}
