use std::collections::{BTreeMap, BTreeSet};

use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::class_like::ClassLikeMetadata;
use mago_codex::metadata::function_like::{FunctionLikeKind, FunctionLikeMetadata, MethodMetadata};
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::atomic::scalar::class_like_string::TClassLikeString;
use mago_codex::ttype::union::TUnion;
use mago_codex::visibility::Visibility;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_span::Span;
use mago_syntax::cst::{
    Access, AnonymousClass, ArgumentList, ArrayElement, ArrowFunction, Assignment,
    AssignmentOperator, Call, Class, ClassLikeMemberSelector, Closure, ClosureUseClauseVariable,
    Enum, Expression, Foreach, ForeachTarget, Function, Global, Instantiation, Literal, Method,
    Return, Static, StaticItem, Trait, TryCatchClause, UnaryPostfix, UnaryPrefix,
    UnaryPrefixOperator, Unset, Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use mago_word::{Word, ascii_lowercase_word, word};
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use crate::syntax::{
    CLASS_CONSTANT, Slot, THIS, argument_value, class_constant, is_this, parameter_name,
    string_literal,
};
use crate::types::{literal_strings, union_of};

mod returned;

pub(crate) use returned::infer_returns;

const CONSTRUCTOR: &str = "__construct";
const EVERY_VARIABLE: &str = "*";

#[derive(Debug, Default)]
pub(crate) struct ByReference {
    methods: BTreeMap<String, Vec<Parameter>>,
    functions: BTreeMap<String, Vec<Parameter>>,
}

#[derive(Debug, Clone)]
pub(crate) struct Parameter {
    position: usize,
    name: String,
    variadic: bool,
}

impl ByReference {
    pub(crate) fn of(metadata: &CodebaseMetadata) -> Self {
        let mut found = Self::default();
        #[expect(
            clippy::iter_over_hash_type,
            reason = "the parameters only answer whether any by-reference parameter matches, which no order changes"
        )]
        for ((class, name), function) in &metadata.function_likes {
            let parameters: Vec<Parameter> = function
                .parameters
                .iter()
                .enumerate()
                .filter(|(_, parameter)| return parameter.flags.is_by_reference())
                .map(|(position, parameter)| {
                    return Parameter {
                        position,
                        name: parameter_name(parameter.name.0.as_bytes()),
                        variadic: parameter.flags.is_variadic(),
                    };
                })
                .collect();
            if parameters.is_empty() {
                continue;
            }
            let into = if class.is_empty() {
                &mut found.functions
            } else {
                &mut found.methods
            };
            into.entry(name.to_string().to_ascii_lowercase())
                .or_default()
                .extend(parameters);
        }
        return found;
    }

    pub(crate) fn function(&self, resolved: &str, local: &str) -> Option<&Vec<Parameter>> {
        return self
            .functions
            .get(&resolved.to_ascii_lowercase())
            .or_else(|| return self.functions.get(&local.to_ascii_lowercase()));
    }

    pub(crate) fn method(&self, name: &str) -> Option<&Vec<Parameter>> {
        return self.methods.get(&name.to_ascii_lowercase());
    }

    pub(crate) fn selected(
        &self,
        method: &ClassLikeMemberSelector<'_>,
    ) -> (Option<&Vec<Parameter>>, bool) {
        return match method {
            ClassLikeMemberSelector::Identifier(identifier) => {
                (self.method(&text(identifier.value)), false)
            }
            _ => (None, true),
        };
    }

    pub(crate) fn writes(parameters: Option<&Vec<Parameter>>, slot: &Slot) -> bool {
        return parameters.into_iter().flatten().any(|parameter| {
            return slot.binds(parameter.position, &parameter.name, parameter.variadic);
        });
    }
}

#[derive(Debug, Clone)]
enum Assigned {
    Parameter { method: String, variable: String },
    New(String),
    NewOwn,
    Null,
    Other,
}

#[derive(Debug, Clone)]
enum Write {
    Assigned(Assigned),
    Other,
}

#[derive(Debug, Default)]
struct Origins {
    classes: BTreeSet<String>,
    variables: BTreeSet<String>,
}

impl Origins {
    fn extend(&mut self, other: Self) {
        self.classes.extend(other.classes);
        self.variables.extend(other.variables);
    }
}

type FunctionKey = (String, String);

#[derive(Debug)]
struct Body {
    key: FunctionKey,
    returns: Vec<Option<Origins>>,
    writes: BTreeMap<String, Vec<Option<Origins>>>,
}

impl Body {
    fn new(scope: &str, name: &[u8]) -> Self {
        return Self {
            key: (scope.to_owned(), text(name).to_ascii_lowercase()),
            returns: Vec::new(),
            writes: BTreeMap::new(),
        };
    }

    fn write(&mut self, variable: &str, origins: Option<Origins>) {
        self.writes
            .entry(variable.to_owned())
            .or_default()
            .push(origins);
    }

    fn returned_classes(&self, parameters: &BTreeSet<String>) -> Option<BTreeSet<String>> {
        if self.writes.contains_key(EVERY_VARIABLE) {
            return None;
        }
        let mut classes = BTreeSet::new();
        let mut seen: BTreeSet<&str> = BTreeSet::new();
        let mut pending: Vec<&Option<Origins>> = self.returns.iter().collect();
        while let Some(origins) = pending.pop() {
            let origins = origins.as_ref()?;
            classes.extend(origins.classes.iter().cloned());
            for variable in &origins.variables {
                if !seen.insert(variable.as_str()) {
                    continue;
                }
                if parameters.contains(&variable.to_ascii_lowercase()) {
                    return None;
                }
                pending.extend(self.writes.get(variable)?);
            }
        }
        return (!classes.is_empty()).then_some(classes);
    }
}

#[derive(Debug, Clone)]
enum Owner {
    Class(String),
    Parent(String),
    Unknown,
}

#[derive(Debug, Clone)]
struct StaticWrite {
    owner: Owner,
    property: Option<String>,
    literal: Option<String>,
}

#[derive(Debug, Default)]
struct Collected {
    writes: Vec<(String, String, Write)>,
    statics: Vec<StaticWrite>,
    dynamic: BTreeSet<String>,
    written: BTreeSet<(String, String, String)>,
    scopes: Vec<Option<String>>,
    frames: Vec<Option<String>>,
    bodies: Vec<Option<Body>>,
    functions: Vec<Body>,
}

impl Collected {
    fn scope(&self) -> Option<&String> {
        return self.scopes.last().and_then(Option::as_ref);
    }

    fn method(&self) -> Option<String> {
        return self.frames.iter().rev().find_map(Clone::clone);
    }

    fn innermost_method(&self) -> Option<&String> {
        return self.frames.last().and_then(Option::as_ref);
    }

    fn written_in_method(&mut self, variable: &str) {
        let (Some(scope), Some(method)) = (self.scope().cloned(), self.method()) else {
            return;
        };
        self.written.insert((scope, method, variable.to_owned()));
    }

    fn written(&mut self, variable: &str, origins: Option<Origins>) {
        if let Some(body) = self.bodies.last_mut().and_then(Option::as_mut) {
            body.write(variable, origins);
        }
        self.written_in_method(variable);
    }

    fn captured(&mut self, variable: &str) {
        let enclosing = self
            .bodies
            .len()
            .checked_sub(2)
            .and_then(|position| return self.bodies.get_mut(position))
            .and_then(Option::as_mut);
        if let Some(body) = enclosing {
            body.write(variable, None);
        }
        self.written_in_method(variable);
    }

    fn returned(&mut self, origins: Option<Origins>) {
        if let Some(body) = self.bodies.last_mut().and_then(Option::as_mut) {
            body.returns.push(origins);
        }
    }

    fn enter_body(&mut self, body: Option<Body>) {
        self.bodies.push(body);
    }

    fn leave_body(&mut self) {
        if let Some(Some(body)) = self.bodies.pop() {
            self.functions.push(body);
        }
    }

    fn property(&mut self, property: &str, write: Write) {
        if let Some(scope) = self.scope().cloned() {
            self.writes.push((scope, property.to_owned(), write));
        }
    }

    fn dynamic(&mut self) {
        if let Some(scope) = self.scope().cloned() {
            self.dynamic.insert(scope);
        }
    }

    fn static_write(&mut self, target: (Owner, Option<String>), literal: Option<String>) {
        let (owner, property) = target;
        self.statics.push(StaticWrite {
            owner,
            property,
            literal,
        });
    }
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn variable_name(variable: &[u8]) -> String {
    return text(variable.strip_prefix(b"$").unwrap_or(variable));
}

enum Target {
    Property(String),
    Dynamic,
}

struct Reader<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
    by_reference: &'n ByReference,
}

impl Reader<'_, '_> {
    fn this_property(expression: &Expression<'_>) -> Option<Target> {
        let (object, property) = match expression {
            Expression::Access(Access::Property(access)) => (access.object, &access.property),
            _ => return None,
        };
        if !is_this(object) {
            return None;
        }
        return Some(match property {
            ClassLikeMemberSelector::Identifier(identifier) => {
                Target::Property(text(identifier.value))
            }
            _ => Target::Dynamic,
        });
    }

    fn static_property(
        &self,
        expression: &Expression<'_>,
        collected: &Collected,
    ) -> Option<(Owner, Option<String>)> {
        let Expression::Access(Access::StaticProperty(access)) = expression else {
            return None;
        };
        let scope = collected.scope().cloned();
        let owner = match access.class {
            Expression::Identifier(identifier) => {
                Owner::Class(text(self.names.get(identifier)).to_ascii_lowercase())
            }
            Expression::Self_(_) | Expression::Static(_) => {
                scope.map_or(Owner::Unknown, Owner::Class)
            }
            Expression::Parent(_) => scope.map_or(Owner::Unknown, Owner::Parent),
            _ => Owner::Unknown,
        };
        let property = match &access.property {
            Variable::Direct(variable) => Some(text(variable.name)),
            Variable::Indirect(_) | Variable::Nested(_) => None,
        };
        return Some((owner, property));
    }

    fn mark(&self, expression: &Expression<'_>, collected: &mut Collected) {
        if let Some(target) = self.static_property(expression, collected) {
            collected.static_write(target, None);
            return;
        }
        if let Some(target) = Self::this_property(expression) {
            match target {
                Target::Property(property) => collected.property(&property, Write::Other),
                Target::Dynamic => collected.dynamic(),
            }
            return;
        }
        match expression {
            Expression::Variable(Variable::Direct(variable)) => {
                collected.written(&variable_name(variable.name), None);
            }
            Expression::Variable(_) => collected.written(EVERY_VARIABLE, None),
            Expression::ArrayAccess(access) => self.mark(access.array, collected),
            Expression::ArrayAppend(append) => self.mark(append.array, collected),
            Expression::Array(array) => self.elements(array.elements.iter(), collected),
            Expression::LegacyArray(array) => self.elements(array.elements.iter(), collected),
            Expression::List(list) => self.elements(list.elements.iter(), collected),
            Expression::Parenthesized(inner) => self.mark(inner.expression, collected),
            _ => {}
        }
    }

    fn elements<'a, 'arena: 'a>(
        &self,
        elements: impl Iterator<Item = &'a ArrayElement<'arena>>,
        collected: &mut Collected,
    ) {
        for element in elements {
            match element {
                ArrayElement::KeyValue(pair) => self.mark(pair.value, collected),
                ArrayElement::Value(value) => self.mark(value.value, collected),
                ArrayElement::Variadic(variadic) => self.mark(variadic.value, collected),
                ArrayElement::Missing(_) => {}
            }
        }
    }

    fn assigned(&self, value: &Expression<'_>, collected: &Collected) -> Assigned {
        return match value {
            Expression::Variable(Variable::Direct(variable)) => collected
                .innermost_method()
                .map_or(Assigned::Other, |method| {
                    return Assigned::Parameter {
                        method: method.clone(),
                        variable: variable_name(variable.name),
                    };
                }),
            Expression::Instantiation(Instantiation { class, .. }) => match class {
                Expression::Identifier(identifier) => {
                    Assigned::New(text(self.names.get(identifier)))
                }
                Expression::Self_(_) | Expression::Static(_) => Assigned::NewOwn,
                _ => Assigned::Other,
            },
            Expression::Literal(Literal::Null(_)) => Assigned::Null,
            _ => Assigned::Other,
        };
    }

    fn arguments(
        &self,
        arguments: &ArgumentList<'_>,
        parameters: Option<&Vec<Parameter>>,
        unknown_callee: bool,
        collected: &mut Collected,
    ) {
        for (position, argument) in arguments.arguments.iter().enumerate() {
            if unknown_callee || ByReference::writes(parameters, &Slot::of(position, argument)) {
                self.mark(argument_value(argument), collected);
            }
        }
    }

    fn origins(&self, expression: &Expression<'_>) -> Option<Origins> {
        if let Some(class) = class_constant(self.names, expression) {
            return Some(Origins {
                classes: BTreeSet::from([class]),
                variables: BTreeSet::new(),
            });
        }
        return match expression {
            Expression::Parenthesized(inner) => self.origins(inner.expression),
            Expression::Throw(_) => Some(Origins::default()),
            Expression::Variable(Variable::Direct(variable)) if variable.name != THIS => {
                Some(Origins {
                    classes: BTreeSet::new(),
                    variables: BTreeSet::from([variable_name(variable.name)]),
                })
            }
            Expression::Match(selection) => {
                self.all(selection.arms.iter().map(|arm| return arm.expression()))
            }
            Expression::Conditional(conditional) => self.all(
                [
                    conditional.then.unwrap_or(conditional.condition),
                    conditional.r#else,
                ]
                .into_iter(),
            ),
            _ => None,
        };
    }

    fn all<'e, 'x: 'e>(
        &self,
        expressions: impl Iterator<Item = &'e Expression<'x>>,
    ) -> Option<Origins> {
        let mut origins = Origins::default();
        for expression in expressions {
            origins.extend(self.origins(expression)?);
        }
        return Some(origins);
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collected> for Reader<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collected: &mut Collected) {
        collected
            .scopes
            .push(Some(text(self.names.get(&class.name)).to_ascii_lowercase()));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collected: &mut Collected) {
        collected.scopes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collected: &mut Collected) {
        collected
            .scopes
            .push(Some(text(self.names.get(&used.name)).to_ascii_lowercase()));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collected: &mut Collected) {
        collected.scopes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, collected: &mut Collected) {
        collected.scopes.push(Some(
            text(self.names.get(&enumeration.name)).to_ascii_lowercase(),
        ));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collected: &mut Collected) {
        collected.scopes.pop();
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, collected: &mut Collected) {
        collected.scopes.push(None);
        collected.frames.push(None);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, collected: &mut Collected) {
        collected.scopes.pop();
        collected.frames.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collected: &mut Collected) {
        let body = collected
            .scope()
            .map(|scope| return Body::new(scope, method.name.value));
        collected.enter_body(body);
        collected
            .frames
            .push(Some(text(method.name.value).to_ascii_lowercase()));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collected: &mut Collected) {
        collected.frames.pop();
        collected.leave_body();
    }

    fn walk_in_closure(&self, _: &'ast Closure<'arena>, collected: &mut Collected) {
        collected.enter_body(None);
        collected.frames.push(None);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collected: &mut Collected) {
        collected.frames.pop();
        collected.leave_body();
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collected: &mut Collected) {
        collected.enter_body(None);
        collected.frames.push(None);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collected: &mut Collected) {
        collected.frames.pop();
        collected.leave_body();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, collected: &mut Collected) {
        collected.enter_body(Some(Body::new("", self.names.get(&function.name))));
        collected.scopes.push(None);
        collected.frames.push(None);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collected: &mut Collected) {
        collected.scopes.pop();
        collected.frames.pop();
        collected.leave_body();
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, collected: &mut Collected) {
        let origins = statement.value.and_then(|value| return self.origins(value));
        collected.returned(origins);
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, collected: &mut Collected) {
        if let Some(target) = self.static_property(assignment.lhs, collected) {
            let literal = if matches!(assignment.operator, AssignmentOperator::Assign(_)) {
                string_literal(assignment.rhs)
            } else {
                None
            };
            collected.static_write(target, literal);
            return;
        }
        match Self::this_property(assignment.lhs) {
            Some(Target::Property(property)) => {
                let write = if matches!(assignment.operator, AssignmentOperator::Assign(_)) {
                    Write::Assigned(self.assigned(assignment.rhs, collected))
                } else {
                    Write::Other
                };
                collected.property(&property, write);
            }
            Some(Target::Dynamic) => collected.dynamic(),
            None => match (&assignment.operator, assignment.lhs) {
                (
                    AssignmentOperator::Assign(_),
                    Expression::Variable(Variable::Direct(variable)),
                ) => collected.written(&variable_name(variable.name), self.origins(assignment.rhs)),
                _ => self.mark(assignment.lhs, collected),
            },
        }
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, collected: &mut Collected) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::Reference(_)
                | UnaryPrefixOperator::PreIncrement(_)
                | UnaryPrefixOperator::PreDecrement(_)
        ) {
            self.mark(unary.operand, collected);
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, collected: &mut Collected) {
        self.mark(unary.operand, collected);
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, collected: &mut Collected) {
        match &foreach.target {
            ForeachTarget::Value(target) => self.mark(target.value, collected),
            ForeachTarget::KeyValue(target) => {
                self.mark(target.key, collected);
                self.mark(target.value, collected);
            }
        }
    }

    fn walk_in_try_catch_clause(
        &self,
        clause: &'ast TryCatchClause<'arena>,
        collected: &mut Collected,
    ) {
        if let Some(variable) = &clause.variable {
            collected.written(&variable_name(variable.name), None);
        }
    }

    fn walk_in_global(&self, global: &'ast Global<'arena>, collected: &mut Collected) {
        for variable in &global.variables {
            match variable {
                Variable::Direct(direct) => {
                    collected.written(&variable_name(direct.name), None);
                }
                _ => collected.written(EVERY_VARIABLE, None),
            }
        }
    }

    fn walk_in_static(&self, statics: &'ast Static<'arena>, collected: &mut Collected) {
        for item in &statics.items {
            let variable = match item {
                StaticItem::Abstract(item) => &item.variable,
                StaticItem::Concrete(item) => &item.variable,
            };
            collected.written(&variable_name(variable.name), None);
        }
    }

    fn walk_in_closure_use_clause_variable(
        &self,
        variable: &'ast ClosureUseClauseVariable<'arena>,
        collected: &mut Collected,
    ) {
        if variable.ampersand.is_some() {
            collected.captured(&variable_name(variable.variable.name));
        }
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, collected: &mut Collected) {
        for value in &unset.values {
            self.mark(value, collected);
        }
    }

    fn walk_in_call(&self, call: &'ast Call<'arena>, collected: &mut Collected) {
        match call {
            Call::Function(function) => {
                let (parameters, unknown) = match function.function {
                    Expression::Identifier(identifier) => (
                        self.by_reference
                            .function(&text(self.names.get(identifier)), &text(identifier.value())),
                        false,
                    ),
                    _ => (None, true),
                };
                self.arguments(&function.argument_list, parameters, unknown, collected);
            }
            Call::Method(method) => {
                let (parameters, unknown) = self.by_reference.selected(&method.method);
                self.arguments(&method.argument_list, parameters, unknown, collected);
            }
            Call::NullSafeMethod(method) => {
                let (parameters, unknown) = self.by_reference.selected(&method.method);
                self.arguments(&method.argument_list, parameters, unknown, collected);
            }
            Call::StaticMethod(method) => {
                let (parameters, unknown) = self.by_reference.selected(&method.method);
                self.arguments(&method.argument_list, parameters, unknown, collected);
            }
        }
    }

    fn walk_in_instantiation(&self, new: &'ast Instantiation<'arena>, collected: &mut Collected) {
        if let Some(arguments) = &new.argument_list {
            let parameters = self.by_reference.method(CONSTRUCTOR);
            self.arguments(arguments, parameters, false, collected);
        }
    }
}

struct Candidate {
    class: Word,
    property: Word,
    protected: bool,
}

fn candidates(metadata: &CodebaseMetadata) -> Vec<Candidate> {
    let mut found = Vec::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "the candidates are sorted before they are returned"
    )]
    for (class, class_like) in &metadata.class_likes {
        if !class_like.kind.is_class() {
            continue;
        }
        #[expect(
            clippy::iter_over_hash_type,
            reason = "the candidates are sorted before they are returned"
        )]
        for (name, property) in &class_like.properties {
            let flags = property.flags;
            let hidden = |visibility: Visibility| {
                return matches!(visibility, Visibility::Private | Visibility::Protected);
            };
            let null_default = property
                .default_type_metadata
                .as_ref()
                .is_none_or(|default| {
                    return default.type_union.is_null();
                });
            if property.type_declaration_metadata.is_some()
                || property.type_metadata.is_some()
                || flags.is_promoted_property()
                || flags.is_static()
                || !property.hooks.is_empty()
                || !hidden(property.read_visibility)
                || !hidden(property.write_visibility)
                || flags.has_default() && !null_default
            {
                continue;
            }
            found.push(Candidate {
                class: *class,
                property: *name,
                protected: property.read_visibility == Visibility::Protected
                    || property.write_visibility == Visibility::Protected,
            });
        }
    }
    found.sort_by(|left, right| {
        return (left.class, left.property).cmp(&(right.class, right.property));
    });
    return found;
}

fn traits_of(metadata: &CodebaseMetadata, class: Word, into: &mut BTreeSet<Word>) {
    let Some(class_like) = metadata.class_likes.get(&class) else {
        return;
    };
    #[expect(
        clippy::iter_over_hash_type,
        reason = "the traits are collected into a set, which no order changes"
    )]
    for used in &class_like.used_traits {
        if into.insert(*used) {
            traits_of(metadata, *used, into);
        }
    }
}

pub(crate) type Subtypes = BTreeMap<Word, Vec<Word>>;

pub(crate) fn subtypes(metadata: &CodebaseMetadata) -> Subtypes {
    let mut subtypes: Subtypes = BTreeMap::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "the subtypes only feed sets of scopes and receivers, which no order changes"
    )]
    for (name, class_like) in &metadata.class_likes {
        let supertypes = class_like
            .direct_parent_class
            .iter()
            .chain(&class_like.direct_parent_interfaces)
            .chain(&class_like.used_traits);
        for supertype in supertypes {
            subtypes
                .entry(ascii_lowercase_word(supertype.as_bytes()))
                .or_default()
                .push(*name);
        }
    }
    return subtypes;
}

fn descendants(subtypes: &Subtypes, class: Word) -> Vec<Word> {
    let mut found = Vec::new();
    let mut seen = BTreeSet::from([class]);
    let mut pending = vec![class];
    while let Some(parent) = pending.pop() {
        for child in subtypes.get(&parent).into_iter().flatten() {
            if seen.insert(*child) {
                found.push(*child);
                pending.push(*child);
            }
        }
    }
    return found;
}

fn with_traits(metadata: &CodebaseMetadata, classes: Vec<Word>) -> BTreeSet<Word> {
    let mut scopes: BTreeSet<Word> = classes.iter().copied().collect();
    for class in classes {
        traits_of(metadata, class, &mut scopes);
    }
    return scopes;
}

fn scopes(
    metadata: &CodebaseMetadata,
    subtypes: &Subtypes,
    candidate: &Candidate,
) -> BTreeSet<Word> {
    let mut classes = vec![candidate.class];
    if candidate.protected {
        classes.extend(descendants(subtypes, candidate.class));
    }
    return with_traits(metadata, classes);
}

pub(crate) type FunctionId = (Word, Word);

struct Returning {
    function: FunctionId,
    overrides: BTreeSet<FunctionId>,
}

fn untyped_return(function: &FunctionLikeMetadata) -> bool {
    return matches!(
        function.kind,
        FunctionLikeKind::Function | FunctionLikeKind::Method
    ) && function
        .return_type_metadata
        .as_ref()
        .is_none_or(|declared| {
            return declared
                .type_union
                .get_single_string()
                .is_some_and(|string| return string.literal.is_none());
        });
}

fn readable_body(function: &FunctionLikeMetadata) -> bool {
    return !function.flags.has_yield() && !abstract_method(function);
}

fn names_a_class(function: &FunctionLikeMetadata, file: &File) -> bool {
    let (Ok(start), Ok(end)) = (
        usize::try_from(function.span.start.offset),
        usize::try_from(function.span.end.offset),
    ) else {
        return false;
    };
    return file.contents.get(start..end).is_some_and(|code| {
        return code
            .windows(CLASS_CONSTANT.len())
            .any(|window| return window.eq_ignore_ascii_case(CLASS_CONSTANT));
    });
}

fn abstract_method(function: &FunctionLikeMetadata) -> bool {
    return function
        .method_metadata
        .as_ref()
        .is_some_and(|method| return method.is_abstract);
}

fn implemented(metadata: &CodebaseMetadata, scope: Word, name: Word) -> Option<FunctionId> {
    return metadata
        .function_likes
        .get(&(scope, name))
        .filter(|function| return !abstract_method(function))
        .map(|_| return (scope, name));
}

enum Provided {
    Nothing,
    Method(FunctionId),
    Unknown,
}

fn from_traits(metadata: &CodebaseMetadata, scope: Word, name: Word) -> Provided {
    let Some(class_like) = metadata.class_likes.get(&scope) else {
        return Provided::Unknown;
    };
    let wanted = class_like
        .trait_alias_map
        .get(&name)
        .copied()
        .unwrap_or(name);
    let mut found: Option<FunctionId> = None;
    #[expect(
        clippy::iter_over_hash_type,
        reason = "two different traits providing the method give up on it, whatever the order"
    )]
    for used in &class_like.used_traits {
        let provided = match implemented(metadata, *used, wanted) {
            Some(own) => own,
            None => match from_traits(metadata, *used, wanted) {
                Provided::Method(provided) => provided,
                Provided::Nothing => continue,
                Provided::Unknown => return Provided::Unknown,
            },
        };
        if found
            .replace(provided)
            .is_some_and(|earlier| return earlier != provided)
        {
            return Provided::Unknown;
        }
    }
    return found.map_or(Provided::Nothing, Provided::Method);
}

fn dispatched(metadata: &CodebaseMetadata, receiver: Word, name: Word) -> Option<FunctionId> {
    let mut current = receiver;
    loop {
        if let Some(own) = implemented(metadata, current, name) {
            return Some(own);
        }
        match from_traits(metadata, current, name) {
            Provided::Method(provided) => return Some(provided),
            Provided::Unknown => return None,
            Provided::Nothing => {}
        }
        let parent = metadata.class_likes.get(&current)?.direct_parent_class?;
        current = ascii_lowercase_word(parent.as_bytes());
    }
}

fn instantiable(metadata: &CodebaseMetadata, class: Word) -> bool {
    return metadata.class_likes.get(&class).is_some_and(|class_like| {
        return class_like.kind.is_enum()
            || class_like.kind.is_class() && !class_like.flags.is_abstract();
    });
}

const fn sealed(owner: &ClassLikeMetadata, method: &MethodMetadata) -> bool {
    return !owner.kind.is_trait()
        && (method.is_final
            || method.visibility.is_private()
            || owner.flags.is_final()
            || owner.kind.is_enum());
}

fn receivers_run(
    metadata: &CodebaseMetadata,
    subtypes: &Subtypes,
    scope: Word,
    name: Word,
) -> Option<BTreeSet<FunctionId>> {
    let mut receivers = descendants(subtypes, scope);
    receivers.push(scope);
    return receivers
        .into_iter()
        .filter(|receiver| return instantiable(metadata, *receiver))
        .map(|receiver| return dispatched(metadata, receiver, name))
        .collect();
}

fn implementations(
    metadata: &CodebaseMetadata,
    subtypes: &Subtypes,
    id: FunctionId,
    function: &FunctionLikeMetadata,
) -> Option<BTreeSet<FunctionId>> {
    let (class, name) = id;
    let Some(method) = &function.method_metadata else {
        return Some(BTreeSet::from([id]));
    };
    if sealed(metadata.class_likes.get(&class)?, method) {
        return Some(BTreeSet::from([id]));
    }
    let mut found = receivers_run(metadata, subtypes, class, name)?;
    if !method.is_abstract {
        found.insert(id);
    }
    return (!found.is_empty()).then_some(found);
}

pub(crate) fn callees(
    metadata: &CodebaseMetadata,
    subtypes: &Subtypes,
    scope: Word,
    name: Word,
) -> Option<BTreeSet<FunctionId>> {
    if let Some(function) = metadata.function_likes.get(&(scope, name)) {
        return implementations(metadata, subtypes, (scope, name), function);
    }
    return receivers_run(metadata, subtypes, scope, name).filter(|found| return !found.is_empty());
}

fn returning(
    metadata: &CodebaseMetadata,
    subtypes: &Subtypes,
    by_id: &BTreeMap<FileId, &File>,
) -> Vec<(Returning, BTreeSet<FileId>)> {
    let mut found = Vec::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "the candidates are sorted before they are returned"
    )]
    for (id, function) in &metadata.function_likes {
        if !untyped_return(function) {
            continue;
        }
        let Some(overrides) = implementations(metadata, subtypes, *id, function) else {
            continue;
        };
        let files: Option<BTreeSet<FileId>> = overrides
            .iter()
            .map(|key| {
                let declared = metadata.function_likes.get(key)?;
                let file = by_id.get(&declared.span.file_id)?;
                return (readable_body(declared) && names_a_class(declared, file))
                    .then_some(declared.span.file_id);
            })
            .collect();
        let Some(files) = files else {
            continue;
        };
        found.push((
            Returning {
                function: *id,
                overrides,
            },
            files,
        ));
    }
    found.sort_by(|left, right| return left.0.function.cmp(&right.0.function));
    return found;
}

fn returned_type(
    metadata: &CodebaseMetadata,
    bodies: &BTreeMap<FunctionKey, Vec<Body>>,
    returning: &Returning,
) -> Option<TUnion> {
    let mut classes = BTreeSet::new();
    for (class, name) in &returning.overrides {
        let function = metadata.function_likes.get(&(*class, *name))?;
        let parameters: BTreeSet<String> = function
            .parameters
            .iter()
            .map(|parameter| {
                return variable_name(parameter.name.0.as_bytes()).to_ascii_lowercase();
            })
            .collect();
        for body in bodies.get(&(class.to_string(), name.to_string()))? {
            classes.extend(body.returned_classes(&parameters)?);
        }
    }
    let atomics: Option<Vec<TAtomic>> = classes
        .iter()
        .map(|class| {
            let found = metadata
                .class_likes
                .get(&ascii_lowercase_word(class.as_bytes()))?;
            return Some(TAtomic::Scalar(TScalar::ClassLikeString(
                TClassLikeString::literal(found.original_name),
            )));
        })
        .collect();
    return union_of(atomics?);
}

fn read(file: &File, by_reference: &ByReference) -> Collected {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = NameResolver::new(&arena).resolve(program);
    let mut collected = Collected::default();
    Reader {
        names: &names,
        by_reference,
    }
    .walk_program(program, &mut collected);
    return collected;
}

struct Writes {
    by_property: BTreeMap<(String, String), Vec<Write>>,
    dynamic: BTreeSet<String>,
    written: BTreeSet<(String, String, String)>,
}

fn writes_in(
    metadata: &CodebaseMetadata,
    files: &[&File],
) -> (Writes, BTreeMap<FunctionKey, Vec<Body>>) {
    let by_reference = ByReference::of(metadata);
    let mut writes = Writes {
        by_property: BTreeMap::new(),
        dynamic: BTreeSet::new(),
        written: BTreeSet::new(),
    };
    let mut bodies: BTreeMap<FunctionKey, Vec<Body>> = BTreeMap::new();
    let collections: Vec<Collected> = files
        .par_iter()
        .map(|file| return read(file, &by_reference))
        .collect();
    for collected in collections {
        for (scope, property, write) in collected.writes {
            writes
                .by_property
                .entry((scope, property))
                .or_default()
                .push(write);
        }
        writes.dynamic.extend(collected.dynamic);
        writes.written.extend(collected.written);
        for body in collected.functions {
            bodies.entry(body.key.clone()).or_default().push(body);
        }
    }
    return (writes, bodies);
}

fn assigned_type(
    metadata: &CodebaseMetadata,
    writes: &Writes,
    scope: &str,
    assigned: &Assigned,
) -> Option<Vec<TAtomic>> {
    return match assigned {
        Assigned::Parameter { method, variable } => {
            let changed = |name: &str| {
                return writes.written.contains(&(
                    scope.to_owned(),
                    method.clone(),
                    name.to_owned(),
                ));
            };
            if changed(variable) || changed(EVERY_VARIABLE) {
                return None;
            }
            let function = metadata
                .function_likes
                .get(&(word(scope.as_bytes()), word(method.as_bytes())))?;
            let parameter = function.parameters.iter().find(|parameter| {
                return variable_name(parameter.name.0.as_bytes()).eq_ignore_ascii_case(variable);
            })?;
            if parameter.flags.is_by_reference() || parameter.flags.is_variadic() {
                return None;
            }
            let declared = parameter
                .type_declaration_metadata
                .as_ref()
                .or(parameter.type_metadata.as_ref())?;
            Some(declared.type_union.types.to_vec())
        }
        Assigned::New(class) => {
            let found = metadata
                .class_likes
                .get(&ascii_lowercase_word(class.as_bytes()))?;
            Some(vec![TAtomic::Object(TObject::Named(TNamedObject::new(
                found.original_name,
            )))])
        }
        Assigned::NewOwn => {
            let found = metadata.class_likes.get(&word(scope.as_bytes()))?;
            found.kind.is_class().then(|| {
                return vec![TAtomic::Object(TObject::Named(TNamedObject::new(
                    found.original_name,
                )))];
            })
        }
        Assigned::Null => Some(vec![TAtomic::Null]),
        Assigned::Other => None,
    };
}

fn inferred_type(
    metadata: &CodebaseMetadata,
    writes: &Writes,
    scopes: &BTreeSet<Word>,
    property: &str,
) -> Option<TUnion> {
    let scope_names: Vec<String> = scopes
        .iter()
        .map(|scope| return scope.to_string())
        .collect();
    if scope_names
        .iter()
        .any(|scope| return writes.dynamic.contains(scope))
    {
        return None;
    }
    let mut atomics = vec![TAtomic::Null];
    let mut seen = false;
    for scope in &scope_names {
        for write in writes
            .by_property
            .get(&(scope.clone(), property.to_owned()))
            .into_iter()
            .flatten()
        {
            let Write::Assigned(assigned) = write else {
                return None;
            };
            atomics.extend(assigned_type(metadata, writes, scope, assigned)?);
            seen = true;
        }
    }
    if !seen {
        return None;
    }
    return union_of(atomics);
}

#[derive(Debug, Default)]
pub(crate) struct Inferred {
    pub(crate) properties: BTreeSet<(Word, Word)>,
    pub(crate) returns: BTreeSet<FunctionId>,
}

fn inferred_metadata(typed: TUnion, span: Span) -> TypeMetadata {
    let mut declared = TypeMetadata::new(typed, span);
    declared.inferred = true;
    return declared;
}

pub(crate) fn infer_types(metadata: &mut CodebaseMetadata, files: &[&File]) -> Inferred {
    let by_id: BTreeMap<FileId, &File> = files
        .iter()
        .map(|file| return (file.file_id(), *file))
        .collect();
    let subtypes = subtypes(metadata);
    let planned: Vec<(Candidate, BTreeSet<Word>, BTreeSet<FileId>)> = candidates(metadata)
        .into_iter()
        .filter_map(|candidate| {
            let scopes = scopes(metadata, &subtypes, &candidate);
            let files: Option<BTreeSet<FileId>> = scopes
                .iter()
                .map(|scope| {
                    let file = metadata.class_likes.get(scope)?.span.file_id;
                    return by_id.contains_key(&file).then_some(file);
                })
                .collect();
            let files = files?;
            return Some((candidate, scopes, files));
        })
        .collect();
    let returning = returning(metadata, &subtypes, &by_id);
    let needed: BTreeSet<FileId> = planned
        .iter()
        .map(|(_, _, files)| return files)
        .chain(returning.iter().map(|(_, files)| return files))
        .flat_map(|files| return files.iter().copied())
        .collect();
    if needed.is_empty() {
        return Inferred::default();
    }
    let read_files: Vec<&File> = needed
        .iter()
        .filter_map(|id| return by_id.get(id).copied())
        .collect();
    let (writes, bodies) = writes_in(metadata, &read_files);
    let properties: Vec<(Word, Word, TUnion)> = planned
        .iter()
        .filter_map(|(candidate, scopes, _)| {
            let property = variable_name(candidate.property.as_bytes());
            let typed = inferred_type(metadata, &writes, scopes, &property)?;
            return Some((candidate.class, candidate.property, typed));
        })
        .collect();
    let returns: Vec<(FunctionId, TUnion)> = returning
        .iter()
        .filter_map(|(returning, _)| {
            let typed = returned_type(metadata, &bodies, returning)?;
            return Some((returning.function, typed));
        })
        .collect();
    let mut inferred = Inferred::default();
    for (class, property, typed) in properties {
        let Some(class_like) = metadata.class_likes.get_mut(&class) else {
            continue;
        };
        inferred.properties.insert((class, property));
        let span = class_like.span;
        let Some(metadata) = class_like.properties.get_mut(&property) else {
            continue;
        };
        metadata.type_metadata = Some(inferred_metadata(typed, metadata.span.unwrap_or(span)));
    }
    for (id, typed) in returns {
        let Some(function) = metadata.function_likes.get_mut(&id) else {
            continue;
        };
        function.return_type_metadata = Some(inferred_metadata(typed, function.span));
        inferred.returns.insert(id);
    }
    return inferred;
}

pub(crate) struct Fed {
    pub(crate) class: Word,
    pub(crate) property: Word,
    pub(crate) parameters: Vec<(Word, String)>,
}

fn fed_by(
    writes: &Writes,
    owner: Word,
    scopes: &BTreeSet<Word>,
    property: &str,
    promoted: bool,
) -> Option<Vec<(Word, String)>> {
    let mut parameters: BTreeSet<(Word, String)> = BTreeSet::new();
    if promoted {
        parameters.insert((owner, property.to_owned()));
    }
    for scope in scopes {
        let name = scope.to_string();
        if writes.dynamic.contains(&name) {
            return None;
        }
        for write in writes
            .by_property
            .get(&(name.clone(), property.to_owned()))
            .into_iter()
            .flatten()
        {
            let Write::Assigned(Assigned::Parameter { method, variable }) = write else {
                return None;
            };
            let changed = |variable: &str| {
                return writes.written.contains(&(
                    name.clone(),
                    method.clone(),
                    variable.to_owned(),
                ));
            };
            if method != CONSTRUCTOR || changed(variable) || changed(EVERY_VARIABLE) {
                return None;
            }
            parameters.insert((*scope, variable.clone()));
        }
    }
    return (!parameters.is_empty()).then(|| return parameters.into_iter().collect());
}

pub(crate) fn fed_by_constructor(
    metadata: &CodebaseMetadata,
    files: &[&File],
    classes: &BTreeSet<Word>,
) -> Vec<Fed> {
    let by_id: BTreeMap<FileId, &File> = files
        .iter()
        .map(|file| return (file.file_id(), *file))
        .collect();
    let subtypes = subtypes(metadata);
    let mut planned: Vec<(Candidate, BTreeSet<Word>, bool)> = Vec::new();
    let mut needed: BTreeSet<FileId> = BTreeSet::new();
    for class in classes {
        let Some(class_like) = metadata.class_likes.get(class) else {
            continue;
        };
        let mut properties: Vec<(&Word, &mago_codex::metadata::property::PropertyMetadata)> =
            class_like.properties.iter().collect();
        properties.sort_by_key(|(name, _)| return **name);
        for (name, property) in properties {
            let hidden = |visibility: Visibility| {
                return matches!(visibility, Visibility::Private | Visibility::Protected);
            };
            if property.flags.is_static()
                || !property.hooks.is_empty()
                || !hidden(property.write_visibility)
            {
                continue;
            }
            let candidate = Candidate {
                class: *class,
                property: *name,
                protected: property.write_visibility == Visibility::Protected,
            };
            let scopes = scopes(metadata, &subtypes, &candidate);
            let files: Option<BTreeSet<FileId>> = scopes
                .iter()
                .map(|scope| {
                    let file = metadata.class_likes.get(scope)?.span.file_id;
                    return by_id.contains_key(&file).then_some(file);
                })
                .collect();
            let Some(files) = files else {
                continue;
            };
            needed.extend(files);
            planned.push((candidate, scopes, property.flags.is_promoted_property()));
        }
    }
    let read_files: Vec<&File> = needed
        .iter()
        .filter_map(|id| return by_id.get(id).copied())
        .collect();
    let (writes, _) = writes_in(metadata, &read_files);
    return planned
        .into_iter()
        .filter_map(|(candidate, scopes, promoted)| {
            let property = variable_name(candidate.property.as_bytes());
            let parameters = fed_by(&writes, candidate.class, &scopes, &property, promoted)?;
            return Some(Fed {
                class: candidate.class,
                property: candidate.property,
                parameters,
            });
        })
        .collect();
}

const STATIC_ACCESS: &[u8] = b"::$";

struct StaticCandidate {
    class: Word,
    property: Word,
    literal: String,
    visibility: Visibility,
}

fn static_candidates(metadata: &CodebaseMetadata) -> Vec<StaticCandidate> {
    let mut found = Vec::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "the candidates are sorted before they are returned"
    )]
    for (class, class_like) in &metadata.class_likes {
        if !class_like.kind.is_class() {
            continue;
        }
        #[expect(
            clippy::iter_over_hash_type,
            reason = "the candidates are sorted before they are returned"
        )]
        for (name, property) in &class_like.properties {
            if !property.flags.is_static() || !property.hooks.is_empty() {
                continue;
            }
            let Some(default) = property.default_type_metadata.as_ref() else {
                continue;
            };
            let literals = literal_strings(&default.type_union);
            let [literal] = literals.as_slice() else {
                continue;
            };
            if default.type_union.types.len() != 1 {
                continue;
            }
            found.push(StaticCandidate {
                class: *class,
                property: *name,
                literal: literal.clone(),
                visibility: property.write_visibility,
            });
        }
    }
    found.sort_by(|left, right| {
        return (left.class, left.property).cmp(&(right.class, right.property));
    });
    return found;
}

fn declaring(metadata: &CodebaseMetadata, class: &str, property: &str) -> Option<Word> {
    let class_like = metadata
        .class_likes
        .get(&ascii_lowercase_word(class.as_bytes()))?;
    return class_like
        .declaring_property_ids
        .get(&word(property.as_bytes()))
        .map(|declaring| return ascii_lowercase_word(declaring.as_bytes()));
}

#[derive(Default)]
struct StaticWrites {
    literals: BTreeMap<(Word, Word), BTreeSet<String>>,
    unknown: BTreeSet<(Word, Word)>,
    unknown_property: BTreeSet<Word>,
    unknown_owner: BTreeSet<Word>,
    anywhere: bool,
}

impl StaticWrites {
    fn record(&mut self, metadata: &CodebaseMetadata, write: StaticWrite) {
        let class = match write.owner {
            Owner::Class(class) => Some(class),
            Owner::Parent(scope) => metadata
                .class_likes
                .get(&word(scope.as_bytes()))
                .and_then(|class_like| return class_like.direct_parent_class)
                .map(|parent| return parent.to_string().to_ascii_lowercase()),
            Owner::Unknown => None,
        };
        match (class, write.property) {
            (None, None) => self.anywhere = true,
            (None, Some(property)) => {
                self.unknown_property.insert(word(property.as_bytes()));
            }
            (Some(class), None) => {
                self.unknown_owner
                    .insert(ascii_lowercase_word(class.as_bytes()));
            }
            (Some(class), Some(property)) => {
                let Some(declaring) = declaring(metadata, &class, &property) else {
                    return;
                };
                let key = (declaring, word(property.as_bytes()));
                match write.literal {
                    Some(literal) => {
                        self.literals.entry(key).or_default().insert(literal);
                    }
                    None => {
                        self.unknown.insert(key);
                    }
                }
            }
        }
    }

    fn keeps(&self, metadata: &CodebaseMetadata, candidate: &StaticCandidate) -> bool {
        let key = (candidate.class, candidate.property);
        return !self.anywhere
            && !self.unknown.contains(&key)
            && !self.unknown_property.contains(&candidate.property)
            && !self.unknown_owner.iter().any(|owner| {
                return metadata.is_instance_of(owner.as_bytes(), candidate.class.as_bytes());
            })
            && self.literals.get(&key).is_none_or(|literals| {
                return literals
                    .iter()
                    .all(|literal| return *literal == candidate.literal);
            });
    }
}

pub(crate) fn infer_static_literals(metadata: &mut CodebaseMetadata, files: &[&File]) {
    let candidates = static_candidates(metadata);
    if candidates.is_empty() {
        return;
    }
    let subtypes = subtypes(metadata);
    let read_ids: BTreeSet<FileId> = files.iter().map(|file| return file.file_id()).collect();
    let readable: Vec<&StaticCandidate> = candidates
        .iter()
        .filter(|candidate| {
            let restricted = match candidate.visibility {
                Visibility::Public => return true,
                Visibility::Protected => {
                    let mut classes = vec![candidate.class];
                    classes.extend(descendants(&subtypes, candidate.class));
                    classes
                }
                Visibility::Private => vec![candidate.class],
            };
            return with_traits(metadata, restricted).iter().all(|scope| {
                return metadata
                    .class_likes
                    .get(scope)
                    .is_some_and(|class_like| return read_ids.contains(&class_like.span.file_id));
            });
        })
        .collect();
    if readable.is_empty() {
        return;
    }
    let by_reference = ByReference::of(metadata);
    let collections: Vec<Collected> = files
        .par_iter()
        .filter(|file| {
            return file
                .contents
                .windows(STATIC_ACCESS.len())
                .any(|window| return window == STATIC_ACCESS);
        })
        .map(|file| return read(file, &by_reference))
        .collect();
    let mut writes = StaticWrites::default();
    for collected in collections {
        for write in collected.statics {
            writes.record(metadata, write);
        }
    }
    let typed: Vec<(Word, Word, TUnion)> = readable
        .iter()
        .filter(|candidate| return writes.keeps(metadata, candidate))
        .filter_map(|candidate| {
            let property = metadata
                .class_likes
                .get(&candidate.class)?
                .properties
                .get(&candidate.property)?;
            let default = property.default_type_metadata.as_ref()?;
            return Some((
                candidate.class,
                candidate.property,
                default.type_union.clone(),
            ));
        })
        .collect();
    for (class, property, union) in typed {
        let Some(class_like) = metadata.class_likes.get_mut(&class) else {
            continue;
        };
        let span = class_like.span;
        let Some(property) = class_like.properties.get_mut(&property) else {
            continue;
        };
        property.type_metadata = Some(inferred_metadata(union, property.span.unwrap_or(span)));
    }
}
