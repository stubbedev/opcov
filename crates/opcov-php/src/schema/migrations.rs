use std::cell::{Cell, RefCell};
use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_database::file::{File, HasFileId};
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, BinaryOperator, Call, Class,
    ClassConstantAccess, ClassLikeConstantSelector, ClassLikeMember, ClassLikeMemberSelector,
    CompositeString, Expression, Extends, Foreach, ForeachBody, ForeachTarget, IfBody, Literal,
    Method, MethodBody, Property, PropertyItem, Statement, StaticMethodCall, StringPart,
    UnaryPrefixOperator, Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use mago_word::Word;

use super::models::{foreign_key_of, key_of, table_of};
use super::{
    Column, Existence, Foreign, Lost, Reference, Schema, Table, foreign_name, plural, sql,
};
use crate::index::Index;
use crate::syntax::{Slot, argument_value, is_this, string_literal};

const MIGRATION: &[u8] = b"Illuminate\\Database\\Migrations\\Migration";
const SCHEMA_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\Schema";
const DB_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\DB";
const UP: &[u8] = b"up";
const INLINED: usize = 4;
const SPRINTF: &[u8] = b"sprintf";
const SCHEMA_READS: [&str; 14] = [
    "hasTable",
    "hasColumn",
    "hasColumns",
    "hasIndex",
    "hasView",
    "getForeignKeys",
    "getColumns",
    "getIndexes",
    "getIndexListing",
    "getTables",
    "getTableListing",
    "getColumnListing",
    "getColumnType",
    "getViews",
];
const CONNECTION_SCHEMA: [&str; 1] = ["getSchemaBuilder"];
const CONNECTION_PROPERTY: &[u8] = b"$connection";
const GET_CONNECTION: &[u8] = b"getConnection";
const MIGRATIONS_DIRECTORY: &str = "database/migrations/";
const DUMP_DIRECTORY: &str = "database/schema";
const DUMP_SUFFIX: &str = "-schema.sql";
const DATABASE_DIRECTORY: &str = "database";
const PHP_EXTENSION: &str = ".php";
const DEFAULT_ID: &str = "id";
const ID_SUFFIX: char = '_';
const INTEGER_COLUMNS: [&str; 20] = [
    "bigIncrements",
    "bigInteger",
    "foreignId",
    "id",
    "increments",
    "integer",
    "integerIncrements",
    "mediumIncrements",
    "mediumInteger",
    "smallIncrements",
    "smallInteger",
    "tinyIncrements",
    "tinyInteger",
    "unsignedBigInteger",
    "unsignedInteger",
    "unsignedMediumInteger",
    "unsignedSmallInteger",
    "unsignedTinyInteger",
    "foreignIdFor",
    "year",
];
const INCREMENTING: [&str; 7] = [
    "bigIncrements",
    "id",
    "increments",
    "integerIncrements",
    "mediumIncrements",
    "smallIncrements",
    "tinyIncrements",
];
const OTHER_COLUMNS: [&str; 38] = [
    "binary",
    "boolean",
    "char",
    "date",
    "dateTime",
    "dateTimeTz",
    "decimal",
    "double",
    "enum",
    "float",
    "foreignUlid",
    "foreignUuid",
    "geography",
    "geometry",
    "ipAddress",
    "json",
    "jsonb",
    "longText",
    "macAddress",
    "mediumText",
    "set",
    "string",
    "text",
    "time",
    "timeTz",
    "timestamp",
    "timestampTz",
    "tinyText",
    "ulid",
    "uuid",
    "vector",
    "unsignedDecimal",
    "unsignedDouble",
    "unsignedFloat",
    "computed",
    "point",
    "polygon",
    "multiPolygon",
];
const MORPHS: [&str; 8] = [
    "morphs",
    "numericMorphs",
    "uuidMorphs",
    "ulidMorphs",
    "nullableMorphs",
    "nullableNumericMorphs",
    "nullableUuidMorphs",
    "nullableUlidMorphs",
];
const NUMERIC_MORPHS: [&str; 4] = [
    "morphs",
    "numericMorphs",
    "nullableMorphs",
    "nullableNumericMorphs",
];
const FOREIGN_COLUMNS: [&str; 4] = ["foreignId", "foreignIdFor", "foreignUlid", "foreignUuid"];
const NEUTRAL_MODIFIERS: [&str; 39] = [
    "after",
    "autoIncrement",
    "charset",
    "collation",
    "comment",
    "default",
    "first",
    "from",
    "startingValue",
    "generatedAs",
    "always",
    "index",
    "invisible",
    "storedAs",
    "unique",
    "unsigned",
    "useCurrent",
    "useCurrentOnUpdate",
    "virtualAs",
    "persisted",
    "spatialIndex",
    "fulltext",
    "isGeometry",
    "projection",
    "type",
    "cascadeOnDelete",
    "cascadeOnUpdate",
    "restrictOnDelete",
    "restrictOnUpdate",
    "nullOnDelete",
    "nullOnUpdate",
    "noActionOnDelete",
    "noActionOnUpdate",
    "onDelete",
    "onUpdate",
    "deferrable",
    "initiallyImmediate",
    "notInitiallyImmediate",
    "lock",
];
const NEUTRAL_COMMANDS: [&str; 18] = [
    "index",
    "unique",
    "spatialIndex",
    "fullText",
    "rawIndex",
    "dropIndex",
    "dropUnique",
    "dropPrimary",
    "dropFullText",
    "dropSpatialIndex",
    "dropIndexIfExists",
    "renameIndex",
    "engine",
    "charset",
    "collation",
    "temporary",
    "comment",
    "create",
];
const DATA_METHODS: [&str; 14] = [
    "transaction",
    "afterCommit",
    "table",
    "insert",
    "update",
    "delete",
    "select",
    "raw",
    "beginTransaction",
    "commit",
    "rollBack",
    "getTablePrefix",
    "affectingStatement",
    "scalar",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Facade {
    Schema,
    Database,
}

fn facade(
    metadata: &CodebaseMetadata,
    names: &ResolvedNames<'_>,
    call: &StaticMethodCall<'_>,
) -> Option<Facade> {
    let Expression::Identifier(identifier) = call.class else {
        return None;
    };
    let class = names.get(identifier);
    if metadata.is_instance_of(class, SCHEMA_FACADE) {
        return Some(Facade::Schema);
    }
    if metadata.is_instance_of(class, DB_FACADE) {
        return Some(Facade::Database);
    }
    return None;
}

const fn selected<'a>(selector: &ClassLikeMemberSelector<'a>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        _ => None,
    };
}

const fn is(name: &[u8], wanted: &str) -> bool {
    return name.eq_ignore_ascii_case(wanted.as_bytes());
}

fn among(name: &[u8], wanted: &[&str]) -> bool {
    return wanted.iter().any(|candidate| return is(name, candidate));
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

fn formatted(format: &str, values: &[String]) -> Option<String> {
    let mut text = String::with_capacity(format.len());
    let mut values = values.iter();
    let mut characters = format.chars();
    while let Some(character) = characters.next() {
        if character != '%' {
            text.push(character);
            continue;
        }
        match characters.next()? {
            '%' => text.push('%'),
            'd' | 's' | 'u' => text.push_str(values.next()?),
            _ => return None,
        }
    }
    return values.next().is_none().then_some(text);
}

fn spread(list: &ArgumentList<'_>) -> bool {
    return list
        .arguments
        .iter()
        .any(|argument| return matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some()));
}

const fn boolean(expression: Option<&Expression<'_>>) -> Option<bool> {
    return match expression {
        None | Some(Expression::Literal(Literal::True(_))) => Some(true),
        Some(Expression::Literal(Literal::False(_))) => Some(false),
        Some(_) => None,
    };
}

fn before_last(subject: &str, search: &str) -> String {
    return subject.rfind(search).map_or_else(
        || return subject.to_owned(),
        |at| return subject.get(..at).unwrap_or_default().to_owned(),
    );
}

struct Touches<'n, 'arena> {
    metadata: &'n CodebaseMetadata,
    names: &'n ResolvedNames<'arena>,
    variable: Option<&'n [u8]>,
}

#[derive(Default)]
struct Touched {
    touched: bool,
    helpers: Vec<Vec<u8>>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Touched> for Touches<'_, 'arena> {
    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        touched: &mut Touched,
    ) {
        let data = selected(&call.method).is_some_and(|method| return among(method, &DATA_METHODS));
        let reading =
            selected(&call.method).is_some_and(|method| return among(method, &SCHEMA_READS));
        match facade(self.metadata, self.names, call) {
            Some(Facade::Schema) if reading => {}
            Some(Facade::Schema) => touched.touched = true,
            Some(Facade::Database) if !data => touched.touched = true,
            Some(Facade::Database) | None => {}
        }
    }

    fn walk_in_method_call(
        &self,
        call: &'ast mago_syntax::cst::MethodCall<'arena>,
        touched: &mut Touched,
    ) {
        let Expression::Variable(Variable::Direct(direct)) = call.object else {
            return;
        };
        if self.variable == Some(direct.name) {
            touched.touched = true;
        } else if direct.name == b"$this" {
            match selected(&call.method) {
                Some(method) => touched.helpers.push(method.to_ascii_lowercase()),
                None => touched.touched = true,
            }
        }
    }
}

struct Located<'ast, 'arena> {
    offset: u32,
    method: Option<&'ast Method<'arena>>,
}

struct Locate;

impl<'ast, 'arena> Walker<'ast, 'arena, Located<'ast, 'arena>> for Locate {
    fn walk_in_method(&self, method: &'ast Method<'arena>, located: &mut Located<'ast, 'arena>) {
        if method.span().start.offset == located.offset {
            located.method = Some(method);
        }
    }
}

struct Calls<'e, 'arena> {
    root: &'e Expression<'arena>,
    calls: Vec<(&'arena [u8], &'e ArgumentList<'arena>)>,
}

fn chain<'e, 'arena>(expression: &'e Expression<'arena>) -> Option<Calls<'e, 'arena>> {
    let mut calls = Vec::new();
    let mut current = expression;
    while let Expression::Call(Call::Method(call)) = current {
        calls.push((selected(&call.method)?, &call.argument_list));
        current = call.object;
    }
    calls.reverse();
    return Some(Calls {
        root: current,
        calls,
    });
}

type Defined = Vec<(String, Column)>;

struct Migrator<'m, 'arena> {
    metadata: &'m CodebaseMetadata,
    names: &'m ResolvedNames<'arena>,
    file: &'m File,
    path: &'m str,
    root: &'m Path,
    members: &'m [ClassLikeMember<'arena>],
    class: Option<Word>,
    index: &'m Index,
    depth: Cell<usize>,
    exits: RefCell<Vec<Vec<Schema>>>,
    others: RefCell<BTreeSet<Vec<u8>>>,
    handles: RefCell<BTreeSet<Vec<u8>>>,
    bound: RefCell<Vec<BTreeMap<Vec<u8>, Bound>>>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Bound {
    Text(String),
    List(Vec<String>),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Ended {
    Running,
    Returned,
}

impl<'arena> Migrator<'_, 'arena> {
    fn text(&self, expression: &Expression<'_>) -> Option<String> {
        if let Some(text) = string_literal(expression) {
            return Some(text);
        }
        if let Expression::Access(Access::ClassConstant(access)) = expression {
            if matches!(access.class, Expression::Self_(_) | Expression::Static(_))
                && let ClassLikeConstantSelector::Identifier(name) = &access.constant
                && let Some(declared) = self.declared_constant(name.value)
            {
                return self.text(declared);
            }
            return self.constant(access);
        }
        if let Expression::Binary(binary) = expression
            && matches!(binary.operator, BinaryOperator::StringConcat(_))
        {
            let mut joined = self.text(binary.lhs)?;
            joined.push_str(&self.text(binary.rhs)?);
            return Some(joined);
        }
        if let Expression::Parenthesized(inner) = expression {
            return self.text(inner.expression);
        }
        if let Expression::CompositeString(
            composite @ (CompositeString::Interpolated(_) | CompositeString::Document(_)),
        ) = expression
        {
            let mut text = String::new();
            for part in composite.parts() {
                match part {
                    StringPart::Literal(literal) => {
                        text.push_str(&String::from_utf8_lossy(literal.value?));
                    }
                    StringPart::Expression(inner) => text.push_str(&self.text(inner)?),
                    StringPart::BracedExpression(braced) => {
                        text.push_str(&self.text(braced.expression)?);
                    }
                }
            }
            return Some(text);
        }
        if let Expression::Literal(Literal::Integer(integer)) = expression {
            return integer.value.map(|value| return value.to_string());
        }
        if let Expression::Call(Call::Function(call)) = expression
            && let Expression::Identifier(function) = call.function
            && function.value().eq_ignore_ascii_case(SPRINTF)
            && !spread(&call.argument_list)
        {
            let mut arguments = call.argument_list.arguments.iter().map(argument_value);
            let format = self.text(arguments.next()?)?;
            let values: Option<Vec<String>> = arguments
                .map(|argument| return self.text(argument))
                .collect();
            return formatted(&format, &values?);
        }
        let Expression::Variable(Variable::Direct(direct)) = expression else {
            return None;
        };
        return match self.binding(direct.name)? {
            Bound::Text(text) => Some(text),
            Bound::List(_) => None,
        };
    }

    fn binding(&self, name: &[u8]) -> Option<Bound> {
        return self
            .bound
            .borrow()
            .last()
            .and_then(|frame| return frame.get(name).cloned());
    }

    fn bind(&self, name: &[u8], value: Option<Bound>) {
        let mut frames = self.bound.borrow_mut();
        let Some(frame) = frames.last_mut() else {
            return;
        };
        match value {
            Some(value) => {
                frame.insert(name.to_vec(), value);
            }
            None => {
                frame.remove(name);
            }
        }
    }

    fn evaluated(&self, expression: &Expression<'_>) -> Option<Bound> {
        if let Some(text) = self.text(expression) {
            return Some(Bound::Text(text));
        }
        return self.texts(expression).map(Bound::List);
    }

    fn declared_constant(&self, name: &[u8]) -> Option<&Expression<'arena>> {
        return self.members.iter().find_map(|member| {
            let ClassLikeMember::Constant(constant) = member else {
                return None;
            };
            return constant
                .items
                .iter()
                .find(|item| return item.name.value == name)
                .map(|item| return item.value);
        });
    }

    fn own_constant(&self, name: &[u8]) -> Option<Vec<String>> {
        return self.texts(self.declared_constant(name)?);
    }

    fn pairs(&self, expression: &Expression<'arena>) -> Option<Vec<(String, Bound)>> {
        let array = match expression {
            Expression::Access(Access::ClassConstant(access))
                if matches!(access.class, Expression::Self_(_) | Expression::Static(_)) =>
            {
                let ClassLikeConstantSelector::Identifier(name) = &access.constant else {
                    return None;
                };
                self.declared_constant(name.value)?
            }
            other => other,
        };
        let elements = match array {
            Expression::Array(array) => array.elements.iter().collect::<Vec<_>>(),
            Expression::LegacyArray(array) => array.elements.iter().collect(),
            _ => return None,
        };
        return elements
            .into_iter()
            .map(|element| {
                let ArrayElement::KeyValue(pair) = element else {
                    return None;
                };
                return Some((self.text(pair.key)?, self.evaluated(pair.value)?));
            })
            .collect();
    }

    fn property(&self, name: &[u8]) -> Option<Vec<String>> {
        let declared = self.members.iter().find_map(|member| {
            let ClassLikeMember::Property(Property::Plain(plain)) = member else {
                return None;
            };
            return plain.items.iter().find_map(|item| {
                return match item {
                    PropertyItem::Concrete(concrete)
                        if concrete.variable.name.strip_prefix(b"$") == Some(name) =>
                    {
                        Some(concrete.value)
                    }
                    _ => None,
                };
            });
        })?;
        return self.texts(declared);
    }

    fn looped(&self, foreach: &Foreach<'arena>, schema: &mut Schema) -> Option<Ended> {
        let rounds: Vec<Vec<(&[u8], Bound)>> = match &foreach.target {
            ForeachTarget::Value(target) => {
                let Expression::Variable(Variable::Direct(bound)) = target.value else {
                    return None;
                };
                self.texts(foreach.expression)?
                    .into_iter()
                    .map(|value| return vec![(bound.name, Bound::Text(value))])
                    .collect()
            }
            ForeachTarget::KeyValue(target) => {
                let (
                    Expression::Variable(Variable::Direct(key)),
                    Expression::Variable(Variable::Direct(value)),
                ) = (target.key, target.value)
                else {
                    return None;
                };
                self.pairs(foreach.expression)?
                    .into_iter()
                    .map(|(name, bound)| {
                        return vec![(key.name, Bound::Text(name)), (value.name, bound)];
                    })
                    .collect()
            }
        };
        let body: Vec<Statement<'arena>> = match &foreach.body {
            ForeachBody::Statement(statement) => vec![(*statement).clone()],
            ForeachBody::ColonDelimited(body) => body.statements.iter().cloned().collect(),
        };
        for round in rounds {
            let mut frame = self.bound.borrow().last().cloned().unwrap_or_default();
            for (name, value) in round {
                frame.insert(name.to_vec(), value);
            }
            self.bound.borrow_mut().push(frame);
            let ended = self.statements(&body, schema);
            self.bound.borrow_mut().pop();
            if ended == Ended::Returned {
                return Some(Ended::Returned);
            }
        }
        return Some(Ended::Running);
    }

    fn constant(&self, access: &ClassConstantAccess<'_>) -> Option<String> {
        let ClassLikeConstantSelector::Identifier(constant) = &access.constant else {
            return None;
        };
        let class = match access.class {
            Expression::Identifier(class) => self.names.get(class).to_vec(),
            Expression::Self_(_) => self.class?.as_bytes().to_vec(),
            _ => return None,
        };
        let inferred = self
            .metadata
            .get_class_constant(&class, constant.value)?
            .inferred_type
            .as_ref()?;
        let [inferred] = inferred.types.as_ref() else {
            return None;
        };
        return match inferred {
            TAtomic::Scalar(TScalar::String(string)) => string
                .get_known_literal_value()
                .map(|value| return String::from_utf8_lossy(value).into_owned()),
            TAtomic::Scalar(TScalar::Integer(integer)) => integer
                .get_literal_value()
                .map(|value| return value.to_string()),
            _ => None,
        };
    }

    fn texts(&self, expression: &Expression<'_>) -> Option<Vec<String>> {
        if let Some(text) = self.text(expression) {
            return Some(vec![text]);
        }
        if let Expression::Variable(Variable::Direct(direct)) = expression
            && let Some(Bound::List(list)) = self.binding(direct.name)
        {
            return Some(list);
        }
        let elements = match expression {
            Expression::Array(array) => array.elements.iter().collect::<Vec<_>>(),
            Expression::LegacyArray(array) => array.elements.iter().collect(),
            Expression::Access(Access::Property(access)) if is_this(access.object) => {
                return self.property(selected(&access.property)?);
            }
            Expression::Access(Access::ClassConstant(access))
                if matches!(access.class, Expression::Self_(_) | Expression::Static(_)) =>
            {
                let ClassLikeConstantSelector::Identifier(name) = &access.constant else {
                    return None;
                };
                return self.own_constant(name.value);
            }
            _ => return None,
        };
        return elements
            .into_iter()
            .map(|element| {
                return match element {
                    ArrayElement::Value(value) => self.text(value.value),
                    _ => None,
                };
            })
            .collect();
    }

    fn helper<'e>(
        &self,
        expression: &'e Expression<'arena>,
    ) -> Option<(&Method<'arena>, &'e ArgumentList<'arena>)> {
        let Expression::Call(Call::Method(call)) = expression else {
            return None;
        };
        let Expression::Variable(Variable::Direct(this)) = call.object else {
            return None;
        };
        if this.name != b"$this" {
            return None;
        }
        let method = selected(&call.method)?;
        return self.members.iter().find_map(|member| {
            return match member {
                ClassLikeMember::Method(found) if found.name.value.eq_ignore_ascii_case(method) => {
                    Some((found, &call.argument_list))
                }
                _ => None,
            };
        });
    }

    fn inline(
        &self,
        (helper, arguments): (&Method<'arena>, &ArgumentList<'arena>),
        schema: &mut Schema,
        at: &Lost,
    ) {
        let MethodBody::Concrete(block) = &helper.body else {
            schema.lose_all(at.clone());
            return;
        };
        if self.depth.get() >= INLINED || spread(arguments) {
            schema.lose_all(at.clone());
            return;
        }
        let frame: BTreeMap<Vec<u8>, Bound> = helper
            .parameter_list
            .parameters
            .iter()
            .enumerate()
            .filter_map(|(position, parameter)| {
                let name = parameter.variable.name;
                let value = argument(arguments, position, &crate::syntax::parameter_name(name))?;
                return Some((name.to_vec(), self.evaluated(value)?));
            })
            .collect();
        self.bound.borrow_mut().push(frame);
        self.depth.set(self.depth.get().saturating_add(1));
        self.frame(block.statements.as_slice(), schema, at);
        self.depth.set(self.depth.get().saturating_sub(1));
        self.bound.borrow_mut().pop();
    }

    fn frame(&self, statements: &[Statement<'arena>], schema: &mut Schema, at: &Lost) {
        self.exits.borrow_mut().push(Vec::new());
        let ended = self.statements(statements, schema);
        let exits = self.exits.borrow_mut().pop().unwrap_or_default();
        let mut ends = exits.into_iter();
        let first = match ended {
            Ended::Running => schema.clone(),
            Ended::Returned => match ends.next() {
                Some(first) => first,
                None => return,
            },
        };
        *schema = ends.fold(first, |met, exit| return met.meet(exit, at));
    }

    fn at(&self, offset: u32) -> Lost {
        return Lost {
            path: self.path.to_owned(),
            line: self.file.line_number(offset).saturating_add(1),
        };
    }

    fn touches(&self, statement: &Statement<'arena>, variable: Option<&[u8]>) -> bool {
        let mut touched = Touched::default();
        Touches {
            metadata: self.metadata,
            names: self.names,
            variable,
        }
        .walk_statement(statement, &mut touched);
        return self.resolved(touched, &mut BTreeSet::new());
    }

    fn touches_expression(&self, expression: &Expression<'arena>, variable: Option<&[u8]>) -> bool {
        let mut touched = Touched::default();
        Touches {
            metadata: self.metadata,
            names: self.names,
            variable,
        }
        .walk_expression(expression, &mut touched);
        return self.resolved(touched, &mut BTreeSet::new());
    }

    fn foreign(&self, helper: &[u8]) -> Option<Touched> {
        let class = self.class?;
        let function = self
            .metadata
            .get_declaring_method(class.as_bytes(), helper)?;
        let source = self
            .index
            .sources
            .iter()
            .find(|source| return source.file.file_id() == function.span.file_id)?;
        let arena = LocalArena::new();
        let program = parse_file(&arena, &source.file);
        let names = NameResolver::new(&arena).resolve(program);
        let mut located = Located {
            offset: function.span.start.offset,
            method: None,
        };
        Locate.walk_program(program, &mut located);
        let method = located.method?;
        let mut touched = Touched::default();
        Touches {
            metadata: self.metadata,
            names: &names,
            variable: None,
        }
        .walk_method(method, &mut touched);
        return Some(touched);
    }

    fn resolved(&self, touched: Touched, seen: &mut BTreeSet<Vec<u8>>) -> bool {
        if touched.touched {
            return true;
        }
        for helper in touched.helpers {
            if !seen.insert(helper.clone()) {
                continue;
            }
            let found = self.members.iter().find_map(|member| {
                return match member {
                    ClassLikeMember::Method(method)
                        if method.name.value.eq_ignore_ascii_case(&helper) =>
                    {
                        Some(method)
                    }
                    _ => None,
                };
            });
            let inner = match found {
                Some(method) => {
                    let mut inner = Touched::default();
                    Touches {
                        metadata: self.metadata,
                        names: self.names,
                        variable: None,
                    }
                    .walk_method(method, &mut inner);
                    inner
                }
                None => match self.foreign(&helper) {
                    Some(inner) => inner,
                    None => return true,
                },
            };
            if self.resolved(inner, seen) {
                return true;
            }
        }
        return false;
    }

    fn statements(&self, statements: &[Statement<'arena>], schema: &mut Schema) -> Ended {
        for statement in statements {
            if self.statement(statement, schema) == Ended::Returned {
                return Ended::Returned;
            }
        }
        return Ended::Running;
    }

    fn statement(&self, statement: &Statement<'arena>, schema: &mut Schema) -> Ended {
        let at = self.at(statement.span().start.offset);
        match statement {
            Statement::Expression(expression) => {
                if let Expression::Assignment(assignment) = expression.expression
                    && let Expression::Variable(Variable::Direct(target)) = assignment.lhs
                {
                    let value = assignment
                        .operator
                        .is_assign()
                        .then(|| return self.evaluated(assignment.rhs))
                        .flatten();
                    self.bind(target.name, value);
                }
                if let Some(helper) = self.helper(expression.expression) {
                    self.inline(helper, schema, &at);
                } else {
                    self.expression(expression.expression, schema, &at);
                }
            }
            Statement::Block(block) => return self.statements(block.statements.as_slice(), schema),
            Statement::If(conditional) => {
                let (first, otherwise): (Vec<&Statement<'arena>>, Option<Vec<&Statement<'arena>>>) =
                    match &conditional.body {
                        IfBody::Statement(body) if body.else_if_clauses.is_empty() => (
                            vec![body.statement],
                            body.else_clause
                                .as_ref()
                                .map(|clause| return vec![clause.statement]),
                        ),
                        IfBody::ColonDelimited(body) if body.else_if_clauses.is_empty() => (
                            body.statements.iter().collect(),
                            body.else_clause
                                .as_ref()
                                .map(|clause| return clause.statements.iter().collect()),
                        ),
                        IfBody::Statement(_) | IfBody::ColonDelimited(_) => {
                            if self.touches(statement, None) {
                                schema.lose_all(at);
                            }
                            return Ended::Running;
                        }
                    };
                let first: Vec<Statement<'arena>> = first.into_iter().cloned().collect();
                let otherwise: Vec<Statement<'arena>> =
                    otherwise.unwrap_or_default().into_iter().cloned().collect();
                match self.condition(conditional.condition, schema) {
                    Some(true) => return self.statements(&first, schema),
                    Some(false) => return self.statements(&otherwise, schema),
                    None => {
                        let mut taken = schema.clone();
                        let mut skipped = schema.clone();
                        let ended = (
                            self.statements(&first, &mut taken),
                            self.statements(&otherwise, &mut skipped),
                        );
                        *schema = match ended {
                            (Ended::Returned, Ended::Returned) => return Ended::Returned,
                            (Ended::Returned, Ended::Running) => skipped,
                            (Ended::Running, Ended::Returned) => taken,
                            (Ended::Running, Ended::Running) => taken.meet(skipped, &at),
                        };
                    }
                }
            }
            Statement::Return(_) => {
                if let Some(frame) = self.exits.borrow_mut().last_mut() {
                    frame.push(schema.clone());
                }
                return Ended::Returned;
            }
            Statement::Foreach(foreach) => {
                if let Some(ended) = self.looped(foreach, schema) {
                    return ended;
                }
                if self.touches(statement, None) {
                    schema.lose_all(at);
                }
            }
            Statement::Noop(_) | Statement::Echo(_) => {}
            _ => {
                if self.touches(statement, None) {
                    schema.lose_all(at);
                }
            }
        }
        return Ended::Running;
    }

    fn condition(&self, condition: &Expression<'arena>, schema: &Schema) -> Option<bool> {
        return match condition {
            Expression::Parenthesized(inner) => self.condition(inner.expression, schema),
            Expression::UnaryPrefix(unary)
                if matches!(unary.operator, UnaryPrefixOperator::Not(_)) =>
            {
                self.condition(unary.operand, schema)
                    .map(|value| return !value)
            }
            Expression::Binary(binary) => {
                let left = self.condition(binary.lhs, schema);
                let right = self.condition(binary.rhs, schema);
                match binary.operator {
                    BinaryOperator::And(_) | BinaryOperator::LowAnd(_) => match (left, right) {
                        (Some(false), _) | (_, Some(false)) => Some(false),
                        (Some(true), Some(true)) => Some(true),
                        _ => None,
                    },
                    BinaryOperator::Or(_) | BinaryOperator::LowOr(_) => match (left, right) {
                        (Some(true), _) | (_, Some(true)) => Some(true),
                        (Some(false), Some(false)) => Some(false),
                        _ => None,
                    },
                    _ => None,
                }
            }
            Expression::Call(Call::StaticMethod(call))
                if facade(self.metadata, self.names, call) == Some(Facade::Schema) =>
            {
                let method = selected(&call.method)?;
                let list = &call.argument_list;
                let existence = if is(method, "hasTable") {
                    schema.has_table(&self.text(argument(list, 0, "table")?)?)
                } else if is(method, "hasColumn") {
                    schema.has_column(
                        &self.text(argument(list, 0, "table")?)?,
                        &self.text(argument(list, 1, "column")?)?,
                    )
                } else if is(method, "hasColumns") {
                    let table = self.text(argument(list, 0, "table")?)?;
                    let columns = self.texts(argument(list, 1, "columns")?)?;
                    let all: Vec<Existence> = columns
                        .iter()
                        .map(|column| return schema.has_column(&table, column))
                        .collect();
                    if all.contains(&Existence::Unknown) {
                        Existence::Unknown
                    } else if all
                        .iter()
                        .all(|existence| return *existence == Existence::Present)
                    {
                        Existence::Present
                    } else {
                        Existence::Absent
                    }
                } else {
                    return None;
                };
                match existence {
                    Existence::Present => Some(true),
                    Existence::Absent => Some(false),
                    Existence::Unknown => None,
                }
            }
            _ => None,
        };
    }

    fn prefix(&self, expression: &Expression<'arena>) -> Option<String> {
        if let Expression::Binary(binary) = expression
            && matches!(binary.operator, BinaryOperator::StringConcat(_))
        {
            return self.prefix(binary.lhs);
        }
        return self.text(expression);
    }

    fn sql(&self, expression: &Expression<'arena>) -> Option<String> {
        if let Some(text) = self.text(expression) {
            return Some(text);
        }
        let Expression::Call(Call::Function(call)) = expression else {
            return None;
        };
        let Expression::Identifier(function) = call.function else {
            return None;
        };
        if !function.value().eq_ignore_ascii_case(b"file_get_contents") {
            return None;
        }
        let path = argument(&call.argument_list, 0, "filename")?;
        let file = match path {
            Expression::Call(Call::Function(helper)) => {
                let Expression::Identifier(helper_name) = helper.function else {
                    return None;
                };
                let relative = self.text(argument(&helper.argument_list, 0, "path")?)?;
                let relative = relative.trim_start_matches('/');
                if helper_name.value().eq_ignore_ascii_case(b"base_path") {
                    self.root.join(relative)
                } else if helper_name.value().eq_ignore_ascii_case(b"database_path") {
                    self.root.join(DATABASE_DIRECTORY).join(relative)
                } else {
                    return None;
                }
            }
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
            {
                let Expression::MagicConstant(mago_syntax::cst::MagicConstant::Directory(_)) =
                    binary.lhs
                else {
                    return None;
                };
                let relative = self.text(binary.rhs)?;
                self.root
                    .join(self.path)
                    .parent()?
                    .join(relative.trim_start_matches('/'))
            }
            _ => return None,
        };
        return std::fs::read_to_string(file).ok();
    }

    fn connection(&self, expression: &Expression<'arena>) -> bool {
        return match expression {
            Expression::Variable(Variable::Direct(direct)) => {
                self.others.borrow().contains(direct.name)
            }
            Expression::Call(Call::StaticMethod(call)) => {
                facade(self.metadata, self.names, call) == Some(Facade::Schema)
                    && selected(&call.method).is_some_and(|method| return is(method, "connection"))
            }
            _ => false,
        };
    }

    fn database_root(&self, root: &Expression<'arena>) -> bool {
        return match root {
            Expression::Variable(Variable::Direct(direct)) => {
                self.handles.borrow().contains(direct.name)
            }
            Expression::Call(Call::StaticMethod(call)) => {
                facade(self.metadata, self.names, call) == Some(Facade::Database)
                    && selected(&call.method).is_some_and(|method| return is(method, "connection"))
            }
            _ => false,
        };
    }

    fn database_connection(
        &self,
        expression: &Expression<'arena>,
        schema: &mut Schema,
        at: &Lost,
    ) -> Option<()> {
        let mut calls = Vec::new();
        let mut current = expression;
        while let Expression::Call(Call::Method(call)) = current {
            calls.push(call);
            current = call.object;
        }
        if !self.database_root(current) {
            return None;
        }
        for call in calls {
            let Some(method) = selected(&call.method) else {
                schema.lose_all(at.clone());
                return Some(());
            };
            if among(method, &["statement", "unprepared"]) {
                match argument(&call.argument_list, 0, "query")
                    .and_then(|query| return self.sql(query))
                {
                    Some(text) => {
                        sql::apply(schema, &text, at);
                    }
                    None => schema.lose_all(at.clone()),
                }
            } else if among(method, &CONNECTION_SCHEMA) {
                schema.lose_all(at.clone());
            }
        }
        return Some(());
    }

    fn elsewhere(&self, expression: &Expression<'arena>, schema: &mut Schema, at: &Lost) -> bool {
        if let Expression::Assignment(assignment) = expression
            && let Expression::Variable(Variable::Direct(name)) = assignment.lhs
            && !matches!(assignment.rhs, Expression::Variable(_))
        {
            if self.connection(assignment.rhs) {
                self.others.borrow_mut().insert(name.name.to_vec());
                return true;
            }
            if self.database_root(assignment.rhs) {
                self.handles.borrow_mut().insert(name.name.to_vec());
                return true;
            }
        }
        let Expression::Call(Call::Method(call)) = expression else {
            return false;
        };
        if self.database_connection(expression, schema, at).is_some() {
            return true;
        }
        if !self.connection(call.object) {
            return false;
        }
        let tables: Option<Vec<String>> = call
            .argument_list
            .arguments
            .iter()
            .take(
                if selected(&call.method).is_some_and(|method| return is(method, "rename")) {
                    2
                } else {
                    1
                },
            )
            .map(|argument| return self.text(argument_value(argument)))
            .collect();
        let creates = selected(&call.method).is_some_and(|method| return is(method, "create"));
        match tables.filter(|tables| return !tables.is_empty()) {
            Some(tables) => {
                for table in tables {
                    schema.lose(&table, at.clone());
                }
            }
            None if creates => schema.unnamed = true,
            None => schema.lose_all(at.clone()),
        }
        return true;
    }

    fn expression(&self, expression: &Expression<'arena>, schema: &mut Schema, at: &Lost) {
        if self.elsewhere(expression, schema, at) {
            return;
        }
        let facaded = match expression {
            Expression::Call(Call::StaticMethod(call)) => facade(self.metadata, self.names, call)
                .zip(selected(&call.method))
                .map(|(facade, method)| return (facade, method, &call.argument_list)),
            _ => None,
        };
        let Some((facade, method, list)) = facaded else {
            if self.touches_expression(expression, None) {
                schema.lose_all(at.clone());
            }
            return;
        };
        if spread(list) {
            schema.lose_all(at.clone());
            return;
        }
        match facade {
            Facade::Database => {
                if among(method, &["statement", "unprepared"]) {
                    let query = argument(list, 0, "query");
                    match query.and_then(|query| return self.sql(query)) {
                        Some(text) => {
                            sql::apply(schema, &text, at);
                        }
                        None if is(method, "statement")
                            && query
                                .and_then(|query| return self.prefix(query))
                                .is_some_and(|prefix| return sql::data_only(&prefix)) => {}
                        None => schema.lose_all(at.clone()),
                    }
                    return;
                }
                if !among(method, &DATA_METHODS) {
                    schema.lose_all(at.clone());
                }
            }
            Facade::Schema => self.schema_call(method, list, schema, at),
        }
    }

    fn schema_call(
        &self,
        method: &[u8],
        list: &ArgumentList<'arena>,
        schema: &mut Schema,
        at: &Lost,
    ) {
        if among(
            method,
            &[
                "disableForeignKeyConstraints",
                "enableForeignKeyConstraints",
            ],
        ) {
            return;
        }
        let Some(table) = argument(
            list,
            0,
            if is(method, "rename") {
                "from"
            } else {
                "table"
            },
        )
        .and_then(|expression| return self.text(expression)) else {
            if is(method, "create") {
                schema.unnamed = true;
            } else {
                schema.lose_all(at.clone());
            }
            return;
        };
        if is(method, "create") || is(method, "table") {
            if is(method, "create") {
                schema.create(&table);
            }
            let Some(callback) = argument(list, 1, "callback") else {
                schema.lose(&table, at.clone());
                return;
            };
            self.blueprint(&table, callback, schema, at);
            return;
        }
        if is(method, "drop") || is(method, "dropIfExists") {
            schema.drop(&table);
            return;
        }
        if is(method, "rename") {
            match argument(list, 1, "to").and_then(|expression| return self.text(expression)) {
                Some(to) => schema.rename(&table, &to),
                None => schema.lose_all(at.clone()),
            }
            return;
        }
        if is(method, "dropColumns") {
            match argument(list, 1, "columns").and_then(|expression| return self.texts(expression))
            {
                Some(columns) => {
                    if let Some(known) = schema.table_mut(&table, at) {
                        for column in columns {
                            known.drop_column(&column);
                        }
                    }
                }
                None => schema.lose(&table, at.clone()),
            }
            return;
        }
        schema.lose_all(at.clone());
    }

    fn blueprint(
        &self,
        table: &str,
        callback: &Expression<'arena>,
        schema: &mut Schema,
        at: &Lost,
    ) {
        let (parameter, statements): (Option<&[u8]>, Vec<Statement<'arena>>) = match callback {
            Expression::Closure(closure) => (
                closure
                    .parameter_list
                    .parameters
                    .first()
                    .map(|parameter| return parameter.variable.name),
                closure.body.statements.iter().cloned().collect(),
            ),
            Expression::ArrowFunction(arrow) => {
                let Some(parameter) = arrow.parameter_list.parameters.first() else {
                    return;
                };
                let mut blueprint = Blueprint {
                    migrator: self,
                    table: table.to_owned(),
                    parameter: parameter.variable.name,
                };
                blueprint.expression(arrow.expression, schema, at);
                return;
            }
            _ => {
                schema.lose(table, at.clone());
                return;
            }
        };
        let Some(parameter) = parameter else {
            return;
        };
        let mut blueprint = Blueprint {
            migrator: self,
            table: table.to_owned(),
            parameter,
        };
        for statement in &statements {
            let at = self.at(statement.span().start.offset);
            match statement {
                Statement::Expression(expression) => {
                    blueprint.expression(expression.expression, schema, &at);
                }
                Statement::Noop(_) | Statement::Return(_) => {}
                _ => {
                    if self.touches(statement, Some(parameter)) {
                        schema.lose(&blueprint.table, at);
                    }
                }
            }
        }
    }
}

struct Blueprint<'b, 'm, 'arena> {
    migrator: &'b Migrator<'m, 'arena>,
    table: String,
    parameter: &'arena [u8],
}

impl<'arena> Blueprint<'_, '_, 'arena> {
    fn expression(&mut self, expression: &Expression<'arena>, schema: &mut Schema, at: &Lost) {
        let Some(calls) = chain(expression) else {
            schema.lose(&self.table, at.clone());
            return;
        };
        let rooted = matches!(calls.root, Expression::Variable(Variable::Direct(direct)) if direct.name == self.parameter);
        if !rooted
            || calls.calls.is_empty()
            || calls.calls.iter().any(|(_, list)| return spread(list))
        {
            if rooted
                || self
                    .migrator
                    .touches_expression(expression, Some(self.parameter))
            {
                schema.lose(&self.table, at.clone());
            }
            return;
        }
        if self.apply(&calls.calls, schema, at).is_none() {
            schema.lose(&self.table, at.clone());
        }
    }

    fn apply(
        &mut self,
        calls: &[(&'arena [u8], &ArgumentList<'arena>)],
        schema: &mut Schema,
        at: &Lost,
    ) -> Option<()> {
        let ((name, list), modifiers) = calls.split_first()?;
        let name = *name;
        if is(name, "rename") {
            let to = self.migrator.text(argument(list, 0, "to")?)?;
            schema.rename(&self.table, &to);
            self.table = to;
            return Some(());
        }
        if is(name, "drop") || is(name, "dropIfExists") {
            schema.drop(&self.table);
            return Some(());
        }
        if is(name, "renameColumn") {
            let from = self.migrator.text(argument(list, 0, "from")?)?;
            let to = self.migrator.text(argument(list, 1, "to")?)?;
            schema.rename_column(&self.table, &from, &to);
            return Some(());
        }
        let table = schema.table_mut(&self.table, at)?;
        if among(name, &NEUTRAL_COMMANDS) {
            return Some(());
        }
        if is(name, "primary") {
            for column in self.migrator.texts(argument(list, 0, "columns")?)? {
                table.set_nullable(&column, false);
            }
            return Some(());
        }
        if self.dropped(name, list, table).is_some() {
            return Some(());
        }
        if is(name, "foreign") {
            let foreign = self.foreign(list, modifiers)?;
            table.foreigns.push(foreign);
            return Some(());
        }
        let (columns, foreign) = self.columns(name, list, modifiers)?;
        let table = schema.table_mut(&self.table, at)?;
        table.columns.extend(columns);
        table.foreigns.extend(foreign);
        return Some(());
    }

    fn dropped(&self, name: &[u8], list: &ArgumentList<'arena>, table: &mut Table) -> Option<()> {
        let metadata = self.migrator.metadata;
        if among(name, &["dropColumn", "removeColumn"]) {
            let mut columns = Vec::new();
            for argument in &list.arguments {
                columns.extend(self.migrator.texts(argument_value(argument))?);
            }
            for column in columns {
                table.drop_column(&column);
            }
            return Some(());
        }
        if among(name, &["dropTimestamps", "dropTimestampsTz"]) {
            table.drop_column("created_at");
            table.drop_column("updated_at");
            return Some(());
        }
        if among(name, &["dropSoftDeletes", "dropSoftDeletesTz"]) {
            let column = argument(list, 0, "column").map_or_else(
                || return Some("deleted_at".to_owned()),
                |expression| return self.migrator.text(expression),
            )?;
            table.drop_column(&column);
            return Some(());
        }
        if is(name, "dropRememberToken") {
            table.drop_column("remember_token");
            return Some(());
        }
        if is(name, "dropMorphs") {
            let morph = self.migrator.text(argument(list, 0, "name")?)?;
            table.drop_column(&format!("{morph}_type"));
            table.drop_column(&format!("{morph}_id"));
            return Some(());
        }
        if is(name, "dropForeign") {
            let index = argument(list, 0, "index")?;
            if let Some(columns) = match index {
                Expression::Array(_) | Expression::LegacyArray(_) => self.migrator.texts(index),
                _ => None,
            } {
                for column in columns {
                    table.drop_foreign_on(&column);
                }
                return Some(());
            }
            return table
                .drop_foreign_named(&self.migrator.text(index)?)
                .then_some(());
        }
        if among(name, &["dropConstrainedForeignId"]) {
            let column = self.migrator.text(argument(list, 0, "column")?)?;
            table.drop_foreign_on(&column);
            table.drop_column(&column);
            return Some(());
        }
        if among(name, &["dropForeignIdFor", "dropConstrainedForeignIdFor"]) {
            let model = self.model(argument(list, 0, "model")?)?;
            let column = match argument(list, 1, "column") {
                Some(column) => self.migrator.text(column)?,
                None => foreign_key_of(metadata, &model)?,
            };
            table.drop_foreign_on(&column);
            if is(name, "dropConstrainedForeignIdFor") {
                table.drop_column(&column);
            }
            return Some(());
        }
        return None;
    }

    fn foreign(
        &self,
        list: &ArgumentList<'arena>,
        modifiers: &[(&'arena [u8], &ArgumentList<'arena>)],
    ) -> Option<Foreign> {
        let [column] = self
            .migrator
            .texts(argument(list, 0, "columns")?)?
            .try_into()
            .ok()?;
        let named = match argument(list, 1, "name") {
            Some(named) => self.migrator.text(named)?,
            None => foreign_name(&self.table, &column),
        };
        let mut referenced = None;
        let mut on = None;
        for (modifier, arguments) in modifiers {
            if is(modifier, "references") {
                referenced = Some(self.migrator.texts(argument(arguments, 0, "columns")?)?);
            } else if is(modifier, "on") {
                on = Some(self.migrator.text(argument(arguments, 0, "table")?)?);
            } else if !among(modifier, &NEUTRAL_MODIFIERS) {
                return None;
            }
        }
        let [referenced] = referenced?.try_into().ok()?;
        return Some(Foreign {
            name: named,
            column,
            reference: Reference {
                table: on?,
                column: referenced,
            },
        });
    }

    fn model(&self, expression: &Expression<'arena>) -> Option<String> {
        let class = crate::syntax::class_or_string(self.migrator.names, expression)?;
        let found = self.migrator.metadata.get_class_like(class.as_bytes())?;
        return Some(found.original_name.to_string());
    }

    fn modified(
        &self,
        column: &str,
        referenced: Option<&(String, String)>,
        foreign_column: bool,
        modifiers: &[(&'arena [u8], &ArgumentList<'arena>)],
    ) -> Option<(bool, Option<Foreign>)> {
        let mut nullable = false;
        let mut foreign: Option<Foreign> = None;
        let mut pending: Option<String> = None;
        for (modifier, arguments) in modifiers {
            if is(modifier, "nullable") {
                nullable = boolean(argument(arguments, 0, "value"))?;
            } else if is(modifier, "primary") {
                nullable = false;
            } else if foreign_column && is(modifier, "constrained") {
                let key = match argument(arguments, 1, "column") {
                    Some(key) => self.migrator.text(key)?,
                    None => referenced.as_ref().map_or_else(
                        || return DEFAULT_ID.to_owned(),
                        |(_, key)| return key.clone(),
                    ),
                };
                let on = match argument(arguments, 0, "table") {
                    Some(table) => self.migrator.text(table)?,
                    None => match referenced {
                        Some((table, _)) => table.clone(),
                        None => plural(&before_last(column, &format!("{ID_SUFFIX}{key}")))?,
                    },
                };
                let index = match argument(arguments, 2, "indexName") {
                    Some(index) => self.migrator.text(index)?,
                    None => foreign_name(&self.table, column),
                };
                foreign = Some(Foreign {
                    name: index,
                    column: column.to_owned(),
                    reference: Reference {
                        table: on,
                        column: key,
                    },
                });
            } else if foreign_column && is(modifier, "references") {
                pending = Some(self.migrator.text(argument(arguments, 0, "column")?)?);
            } else if pending.is_some() && is(modifier, "on") {
                let on = self.migrator.text(argument(arguments, 0, "table")?)?;
                foreign = Some(Foreign {
                    name: foreign_name(&self.table, column),
                    column: column.to_owned(),
                    reference: Reference {
                        table: on,
                        column: pending.take()?,
                    },
                });
            } else if !(is(modifier, "change") || among(modifier, &NEUTRAL_MODIFIERS)) {
                return None;
            }
        }
        return pending.is_none().then_some((nullable, foreign));
    }

    fn columns(
        &self,
        name: &[u8],
        list: &ArgumentList<'arena>,
        modifiers: &[(&'arena [u8], &ArgumentList<'arena>)],
    ) -> Option<(Defined, Option<Foreign>)> {
        let metadata = self.migrator.metadata;
        match multiple(self.migrator, name, list) {
            Multiple::Columns(columns) => {
                return modifiers
                    .iter()
                    .all(|(modifier, _)| return among(modifier, &NEUTRAL_MODIFIERS))
                    .then_some((columns, None));
            }
            Multiple::Unreadable => return None,
            Multiple::Single => {}
        }
        let integer = among(name, &INTEGER_COLUMNS);
        if !integer && !among(name, &OTHER_COLUMNS) {
            return None;
        }
        let named = |default: Option<&str>| -> Option<String> {
            return argument(list, 0, "column").map_or_else(
                || return default.map(str::to_owned),
                |expression| return self.migrator.text(expression),
            );
        };
        let (column, referenced) = if is(name, "foreignIdFor") {
            let model = self.model(argument(list, 0, "model")?)?;
            let referenced = (table_of(metadata, &model)?, key_of(metadata, &model)?);
            let column = match argument(list, 1, "column") {
                Some(column) => self.migrator.text(column)?,
                None => foreign_key_of(metadata, &model)?,
            };
            (column, Some(referenced))
        } else if is(name, "id") {
            (named(Some(DEFAULT_ID))?, None)
        } else {
            (named(None)?, None)
        };
        let (nullable, foreign) = self.modified(
            &column,
            referenced.as_ref(),
            among(name, &FOREIGN_COLUMNS),
            modifiers,
        )?;
        let columns = vec![(
            column,
            Column {
                nullable: nullable && !among(name, &INCREMENTING),
                integer,
            },
        )];
        return Some((columns, foreign));
    }
}

enum Multiple {
    Columns(Defined),
    Single,
    Unreadable,
}

fn multiple(migrator: &Migrator<'_, '_>, name: &[u8], list: &ArgumentList<'_>) -> Multiple {
    let column = |column: &str, nullable: bool, integer: bool| {
        return (column.to_owned(), Column { nullable, integer });
    };
    if among(
        name,
        &[
            "timestamps",
            "nullableTimestamps",
            "timestampsTz",
            "datetimes",
        ],
    ) {
        return Multiple::Columns(vec![
            column("created_at", true, false),
            column("updated_at", true, false),
        ]);
    }
    if among(
        name,
        &["softDeletes", "softDeletesTz", "softDeletesDatetime"],
    ) {
        let Some(named) = argument(list, 0, "column").map_or_else(
            || return Some("deleted_at".to_owned()),
            |expression| return migrator.text(expression),
        ) else {
            return Multiple::Unreadable;
        };
        return Multiple::Columns(vec![column(&named, true, false)]);
    }
    if is(name, "rememberToken") {
        return Multiple::Columns(vec![column("remember_token", true, false)]);
    }
    if !among(name, &MORPHS) {
        return Multiple::Single;
    }
    let Some(morph) =
        argument(list, 0, "name").and_then(|expression| return migrator.text(expression))
    else {
        return Multiple::Unreadable;
    };
    let nullable = name.starts_with(b"nullable");
    let integer = among(name, &NUMERIC_MORPHS);
    return Multiple::Columns(vec![
        column(&format!("{morph}_type"), nullable, false),
        column(&format!("{morph}_id"), nullable, integer),
    ]);
}

struct Ups<'m> {
    metadata: &'m CodebaseMetadata,
}

fn extends_migration(
    metadata: &CodebaseMetadata,
    names: &ResolvedNames<'_>,
    extends: Option<&Extends<'_>>,
) -> bool {
    return extends.is_some_and(|extends| {
        return extends
            .types
            .iter()
            .any(|parent| return metadata.is_instance_of(names.get(parent), MIGRATION));
    });
}

fn up_of<'ast, 'arena>(members: &'ast [ClassLikeMember<'arena>]) -> Option<&'ast Method<'arena>> {
    return members.iter().find_map(|member| {
        return match member {
            ClassLikeMember::Method(method) if method.name.value.eq_ignore_ascii_case(UP) => {
                Some(method)
            }
            _ => None,
        };
    });
}

type Up<'ast, 'arena> = (
    &'ast Method<'arena>,
    &'ast [ClassLikeMember<'arena>],
    Option<Word>,
);

struct Found<'ast, 'arena, 'n> {
    names: &'n ResolvedNames<'arena>,
    file: &'n File,
    ups: Vec<Up<'ast, 'arena>>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Found<'ast, 'arena, '_>> for Ups<'_> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, found: &mut Found<'ast, 'arena, '_>) {
        if extends_migration(self.metadata, found.names, class.extends.as_ref()) {
            let members = class.members.as_slice();
            let named = self
                .metadata
                .get_class_like(found.names.get(&class.name))
                .map(|class_like| return class_like.name);
            found
                .ups
                .extend(up_of(members).map(|up| return (up, members, named)));
        }
    }

    fn walk_in_anonymous_class(
        &self,
        class: &'ast AnonymousClass<'arena>,
        found: &mut Found<'ast, 'arena, '_>,
    ) {
        if extends_migration(self.metadata, found.names, class.extends.as_ref()) {
            let members = class.members.as_slice();
            let named = self
                .metadata
                .get_anonymous_class(found.file, class.span())
                .map(|class_like| return class_like.name);
            found
                .ups
                .extend(up_of(members).map(|up| return (up, members, named)));
        }
    }
}

fn connected(members: &[ClassLikeMember<'_>]) -> bool {
    return members.iter().any(|member| {
        return match member {
            ClassLikeMember::Method(method) => {
                method.name.value.eq_ignore_ascii_case(GET_CONNECTION)
            }
            ClassLikeMember::Property(Property::Plain(plain)) => plain.items.iter().any(|item| {
                return match item {
                    PropertyItem::Concrete(concrete) => {
                        concrete.variable.name == CONNECTION_PROPERTY
                            && !matches!(concrete.value, Expression::Literal(Literal::Null(_)))
                    }
                    PropertyItem::Abstract(_) => false,
                };
            }),
            _ => false,
        };
    });
}

fn migration_name(path: &str) -> Option<&str> {
    let file = path.strip_prefix(MIGRATIONS_DIRECTORY)?;
    if file.contains('/') {
        return None;
    }
    return file
        .strip_suffix(PHP_EXTENSION)
        .filter(|name| return name.contains('_'));
}

fn dump(root: &Path, schema: &mut Schema) -> BTreeSet<String> {
    let directory = root.join(DUMP_DIRECTORY);
    let Ok(entries) = std::fs::read_dir(&directory) else {
        return BTreeSet::new();
    };
    let mut dumps: Vec<String> = entries
        .filter_map(Result::ok)
        .map(|entry| return entry.file_name().to_string_lossy().into_owned())
        .filter(|name| return name.ends_with(DUMP_SUFFIX))
        .collect();
    dumps.sort();
    let at = |name: &str| {
        return Lost {
            path: format!("{DUMP_DIRECTORY}/{name}"),
            line: 1,
        };
    };
    let [only] = dumps.as_slice() else {
        if let Some(first) = dumps.first() {
            schema.lose_all(at(first));
        }
        return BTreeSet::new();
    };
    let Ok(text) = std::fs::read_to_string(directory.join(only)) else {
        schema.lose_all(at(only));
        return BTreeSet::new();
    };
    return sql::apply(schema, &text, &at(only)).into_iter().collect();
}

pub(crate) fn built(index: &Index) -> Schema {
    let mut schema = Schema::default();
    let root = index.root();
    let ran = dump(root, &mut schema);
    let mut migrations: Vec<(&str, &crate::index::Source)> = index
        .sources
        .iter()
        .filter_map(|source| {
            return migration_name(&source.path).map(|name| return (name, source));
        })
        .filter(|(name, _)| return !ran.contains(*name))
        .collect();
    migrations.sort_by(|(left, _), (right, _)| return left.cmp(right));
    for (_, source) in migrations {
        let arena = LocalArena::new();
        let program = parse_file(&arena, &source.file);
        let names = NameResolver::new(&arena).resolve(program);
        let mut found = Found {
            names: &names,
            file: &source.file,
            ups: Vec::new(),
        };
        Ups {
            metadata: &index.metadata,
        }
        .walk_program(program, &mut found);
        let [(up, members, class)] = found.ups.as_slice() else {
            if found.ups.len() > 1 {
                schema.lose_all(Lost {
                    path: source.path.clone(),
                    line: 1,
                });
            }
            continue;
        };
        let migrator = Migrator {
            metadata: &index.metadata,
            names: &names,
            file: &source.file,
            path: &source.path,
            root,
            members,
            class: *class,
            index,
            depth: Cell::new(0),
            exits: RefCell::new(Vec::new()),
            others: RefCell::new(BTreeSet::new()),
            handles: RefCell::new(BTreeSet::new()),
            bound: RefCell::new(vec![BTreeMap::new()]),
        };
        let MethodBody::Concrete(block) = &up.body else {
            continue;
        };
        let at = migrator.at(up.span().start.offset);
        if connected(members) {
            let mut elsewhere = schema.clone();
            migrator.frame(block.statements.as_slice(), &mut elsewhere, &at);
            schema.lose_changed(&elsewhere, &at);
        } else {
            migrator.frame(block.statements.as_slice(), &mut schema, &at);
        }
    }
    return schema;
}
