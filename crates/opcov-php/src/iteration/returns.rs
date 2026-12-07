use std::cell::{Cell, RefCell};
use std::collections::{BTreeMap, BTreeSet};
use std::slice;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::union::TUnion;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, Assignment, Call,
    ClassConstantAccess, ClassLikeConstantSelector, ClassLikeMemberSelector, Closure,
    ClosureUseClauseVariable, Construct, Echo, EvalConstruct, Expression, For, ForBody, Foreach,
    ForeachBody, ForeachTarget, Function, FunctionCall, FunctionLikeParameter, Global, IfBody,
    IncludeConstruct, IncludeOnceConstruct, IndirectVariable, Label, Literal, MatchArm, Method,
    MethodBody, MethodCall, NestedVariable, PropertyAccess, RequireConstruct, RequireOnceConstruct,
    Return, Statement, StaticAbstractItem, StaticConcreteItem, StaticItem, UnaryPostfix,
    UnaryPrefix, UnaryPrefixOperator, Unset, Variable, VariadicArrayElement, WhileBody,
};
use mago_syntax::cst::{BinaryOperator, DirectVariable, If};
use mago_syntax::walker::Walker;
use mago_word::{Word, ascii_lowercase_word};

use super::keys::{Evaluate, Here, Keys, Kind, Value};
use super::{Check, Comparison, FunctionId, KeyGap, Side, bare, is_reference, non_empty, variable};
use crate::laravel::{Attribute, model_attribute};
use crate::syntax::{argument_value, string_literal};

const COLLECTION: &[u8] = b"Illuminate\\Support\\Collection";
const TRUSTED: [&[u8]; 3] = [
    b"Illuminate\\Support\\Collection",
    b"Illuminate\\Support\\Traits\\EnumeratesValues",
    b"Illuminate\\Database\\Eloquent\\Collection",
];
const PRIMITIVES: [&[u8]; 12] = [
    b"__construct",
    b"newInstance",
    b"getArrayableItems",
    b"isEmpty",
    b"isNotEmpty",
    b"count",
    b"getIterator",
    b"map",
    b"values",
    b"keys",
    b"all",
    b"toArray",
];
const PRESERVING: [&[u8]; 5] = [b"map", b"values", b"keys", b"all", b"toArray"];
const KEYING: [&[u8]; 2] = [b"keyBy", b"groupBy"];
const RETRIEVING: [&[u8]; 2] = [b"valueRetriever", b"useAsCallable"];
const GROUP_BY: &[u8] = b"groupBy";
const NESTED_KEY: [char; 3] = ['.', '*', '{'];
const DATABASE_ROW: &[u8] = b"stdClass";
const MODEL: &[u8] = b"Illuminate\\Database\\Eloquent\\Model";
const ARRAYISH: [&[u8]; 3] = [
    b"Illuminate\\Contracts\\Support\\Arrayable",
    b"Traversable",
    b"ArrayAccess",
];
const OVERWRITING: [&[u8]; 2] = [b"extract", b"parse_str"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Holder {
    Array,
    Collection,
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Fact {
    holder: Holder,
    rows: Option<TUnion>,
    value: Option<Value>,
    through: Option<Vec<FunctionId>>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Bound {
    min: i64,
    max: i64,
}

impl Bound {
    const fn single(value: i64) -> Self {
        return Self {
            min: value,
            max: value,
        };
    }

    const fn at_least(min: i64) -> Self {
        return Self { min, max: i64::MAX };
    }

    const fn at_most(max: i64) -> Self {
        return Self { min: i64::MIN, max };
    }

    fn between(self, other: Self) -> Option<Self> {
        let (min, max) = (self.min.max(other.min), self.max.min(other.max));
        return (min <= max).then_some(Self { min, max });
    }

    fn hull(self, other: Self) -> Self {
        return Self {
            min: self.min.min(other.min),
            max: self.max.max(other.max),
        };
    }

    const fn subtract(self, other: Self) -> Self {
        return Self {
            min: self.min.saturating_sub(other.max),
            max: self.max.saturating_sub(other.min),
        };
    }

    const fn add(self, other: Self) -> Self {
        return Self {
            min: self.min.saturating_add(other.min),
            max: self.max.saturating_add(other.max),
        };
    }

    fn multiply(self, other: Self) -> Option<Self> {
        let products = [
            self.min.saturating_mul(other.min),
            self.min.saturating_mul(other.max),
            self.max.saturating_mul(other.min),
            self.max.saturating_mul(other.max),
        ];
        return Some(Self {
            min: *products.iter().min()?,
            max: *products.iter().max()?,
        });
    }

    fn holds(self, comparison: Comparison, other: Self) -> Option<bool> {
        return match comparison {
            Comparison::Less => {
                if self.max < other.min {
                    Some(true)
                } else if self.min >= other.max {
                    Some(false)
                } else {
                    None
                }
            }
            Comparison::AtMost => {
                if self.max <= other.min {
                    Some(true)
                } else if self.min > other.max {
                    Some(false)
                } else {
                    None
                }
            }
            Comparison::Greater => other.holds(Comparison::Less, self),
            Comparison::AtLeast => other.holds(Comparison::AtMost, self),
            Comparison::Equal | Comparison::Identical => {
                if self == other {
                    Some(true)
                } else if self.max < other.min || other.max < self.min {
                    Some(false)
                } else {
                    None
                }
            }
            Comparison::NotEqual | Comparison::NotIdentical => {
                return self
                    .holds(Comparison::Equal, other)
                    .map(|equal| return !equal);
            }
        };
    }

    const fn exact(self) -> Option<i64> {
        return if self.min == self.max {
            Some(self.min)
        } else {
            None
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
enum Term {
    Variable(Vec<u8>),
    Integer(i64),
}

impl Term {
    fn variable(&self) -> Option<&[u8]> {
        return match self {
            Self::Variable(name) => Some(name),
            Self::Integer(_) => None,
        };
    }

    fn mentions(&self, variables: &BTreeSet<Vec<u8>>) -> bool {
        return self
            .variable()
            .is_some_and(|name| return variables.contains(name));
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
struct Relation {
    less: Term,
    more: Term,
    strict: bool,
}

impl Relation {
    fn mentions(&self, variables: &BTreeSet<Vec<u8>>) -> bool {
        return self.less.mentions(variables) || self.more.mentions(variables);
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
struct Facts {
    non_empty: BTreeMap<Vec<u8>, Fact>,
    counted: BTreeMap<Vec<u8>, BTreeSet<Vec<u8>>>,
    integers: BTreeMap<Vec<u8>, Bound>,
    relations: BTreeSet<Relation>,
}

impl Facts {
    fn with(mut self, other: Self) -> Self {
        self.non_empty.extend(other.non_empty);
        for (name, sources) in other.counted {
            self.counted.entry(name).or_default().extend(sources);
        }
        for (name, bound) in other.integers {
            self.integers
                .entry(name)
                .and_modify(|held| return *held = held.between(bound).unwrap_or(*held))
                .or_insert(bound);
        }
        self.relations.extend(other.relations);
        return self;
    }

    fn meet(mut self, other: &Self) -> Self {
        self.non_empty
            .retain(|name, fact| return other.non_empty.get(name) == Some(fact));
        self.counted.retain(|name, sources| {
            let Some(theirs) = other.counted.get(name) else {
                return false;
            };
            sources.retain(|source| return theirs.contains(source));
            return !sources.is_empty();
        });
        self.integers = std::mem::take(&mut self.integers)
            .into_iter()
            .filter_map(|(name, bound)| {
                let theirs = other.integers.get(&name)?;
                return Some((name, bound.hull(*theirs)));
            })
            .collect();
        self.relations
            .retain(|relation| return other.relations.contains(relation));
        return self;
    }

    fn disturbed(mut self, touched: &Touched, effectful: bool) -> Self {
        if touched.everything {
            return Self::default();
        }
        self.non_empty.retain(|name, fact| {
            return !(touched.variables.contains(name)
                || effectful && fact.holder == Holder::Collection);
        });
        self.counted.retain(|name, sources| {
            if touched.variables.contains(name) {
                return false;
            }
            sources.retain(|source| return !touched.variables.contains(source));
            return !sources.is_empty();
        });
        self.integers
            .retain(|name, _| return !touched.variables.contains(name));
        self.relations
            .retain(|relation| return !relation.mentions(&touched.variables));
        return self;
    }

    fn counted(mut self, name: &[u8], source: &[u8]) -> Self {
        for sources in self.counted.values_mut() {
            sources.remove(name);
        }
        self.counted.remove(name);
        self.counted
            .entry(name.to_vec())
            .or_default()
            .insert(source.to_vec());
        self.counted
            .entry(source.to_vec())
            .or_default()
            .insert(name.to_vec());
        return self;
    }

    fn equivalents(&self, name: &[u8]) -> BTreeSet<Vec<u8>> {
        let mut found = BTreeSet::new();
        let mut frontier = vec![name.to_vec()];
        while let Some(current) = frontier.pop() {
            if !found.insert(current.clone()) {
                continue;
            }
            if let Some(sources) = self.counted.get(&current) {
                frontier.extend(sources.iter().cloned());
            }
        }
        found.remove(name);
        return found;
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Ungrouped {
    Rows { key: String },
    Attribute { model: String, key: String },
}

#[derive(Default)]
struct Effected<'p> {
    effectful: bool,
    iterated: Vec<Span>,
    metadata: Option<&'p CodebaseMetadata>,
    artifacts: Option<&'p AnalysisArtifacts>,
    free: Vec<Span>,
}

struct Effects;

impl<'ast, 'arena, 'p> Walker<'ast, 'arena, Effected<'p>> for Effects {
    fn walk_in_expression(
        &self,
        expression: &'ast Expression<'arena>,
        effected: &mut Effected<'p>,
    ) {
        if effected.free.contains(&expression.span()) {
            return;
        }
        let (metadata, artifacts) = (effected.metadata, effected.artifacts);
        let free = match expression {
            Expression::Literal(_)
            | Expression::MagicConstant(_)
            | Expression::ConstantAccess(_)
            | Expression::Identifier(_)
            | Expression::Closure(_)
            | Expression::ArrowFunction(_)
            | Expression::Self_(_)
            | Expression::Static(_)
            | Expression::Parent(_)
            | Expression::Variable(Variable::Direct(_))
            | Expression::Parenthesized(_)
            | Expression::Array(_)
            | Expression::LegacyArray(_)
            | Expression::Access(Access::ClassConstant(_))
            | Expression::Conditional(_)
            | Expression::Construct(Construct::Isset(_) | Construct::Empty(_)) => true,
            Expression::Access(Access::Property(property)) => matches!(
                (metadata, artifacts),
                (Some(metadata), Some(artifacts)) if plain_property(metadata, artifacts, property)
            ),
            Expression::Binary(binary) => {
                !matches!(binary.operator, BinaryOperator::StringConcat(_))
            }
            Expression::UnaryPrefix(unary) => match unary.operator {
                UnaryPrefixOperator::Not(_)
                | UnaryPrefixOperator::Negation(_)
                | UnaryPrefixOperator::Plus(_)
                | UnaryPrefixOperator::BitwiseNot(_) => true,
                UnaryPrefixOperator::PreIncrement(_) | UnaryPrefixOperator::PreDecrement(_) => {
                    variable(unary.operand).is_some()
                }
                _ => false,
            },
            Expression::UnaryPostfix(unary) => variable(unary.operand).is_some(),
            Expression::Assignment(assignment) => variable(assignment.lhs).is_some(),
            _ => false,
        };
        if !free {
            effected.effectful = true;
        }
    }

    fn walk_in_variadic_array_element(
        &self,
        _: &'ast VariadicArrayElement<'arena>,
        effected: &mut Effected<'p>,
    ) {
        effected.effectful = true;
    }

    fn walk_in_echo(&self, _: &'ast Echo<'arena>, effected: &mut Effected<'p>) {
        effected.effectful = true;
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, effected: &mut Effected<'p>) {
        let Some(artifacts) = effected.artifacts else {
            return;
        };
        for value in &unset.values {
            let Expression::ArrayAccess(access) = *value else {
                continue;
            };
            if matches!(access.array, Expression::Variable(Variable::Direct(_)))
                && artifacts
                    .get_expression_type(access.array)
                    .is_some_and(array)
            {
                effected.free.push(value.span());
            }
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, effected: &mut Effected<'p>) {
        effected.iterated.push(foreach.expression.span());
    }
}

#[derive(Debug, Default)]
struct Touched {
    variables: BTreeSet<Vec<u8>>,
    everything: bool,
    labels: bool,
}

struct Toucher;

impl<'ast, 'arena> Walker<'ast, 'arena, Touched> for Toucher {
    fn walk_in_direct_variable(
        &self,
        variable: &'ast DirectVariable<'arena>,
        touched: &mut Touched,
    ) {
        touched.variables.insert(variable.name.to_vec());
    }

    fn walk_in_indirect_variable(&self, _: &'ast IndirectVariable<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_nested_variable(&self, _: &'ast NestedVariable<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, touched: &mut Touched) {
        if let Expression::Identifier(identifier) = call.function
            && one_of(
                identifier
                    .value()
                    .strip_prefix(b"\\")
                    .unwrap_or_else(|| return identifier.value()),
                &OVERWRITING,
            )
        {
            touched.everything = true;
        }
    }

    fn walk_in_eval_construct(&self, _: &'ast EvalConstruct<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_include_construct(&self, _: &'ast IncludeConstruct<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_include_once_construct(
        &self,
        _: &'ast IncludeOnceConstruct<'arena>,
        touched: &mut Touched,
    ) {
        touched.everything = true;
    }

    fn walk_in_require_construct(&self, _: &'ast RequireConstruct<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_require_once_construct(
        &self,
        _: &'ast RequireOnceConstruct<'arena>,
        touched: &mut Touched,
    ) {
        touched.everything = true;
    }

    fn walk_in_label(&self, _: &'ast Label<'arena>, touched: &mut Touched) {
        touched.labels = true;
    }
}

struct Writes;

impl<'ast, 'arena> Walker<'ast, 'arena, Touched> for Writes {
    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, touched: &mut Touched) {
        Toucher.walk_expression(assignment.lhs, touched);
    }

    fn walk_in_foreach_target(&self, target: &'ast ForeachTarget<'arena>, touched: &mut Touched) {
        Toucher.walk_foreach_target(target, touched);
    }

    fn walk_in_argument(&self, argument: &'ast Argument<'arena>, touched: &mut Touched) {
        Toucher.walk_argument(argument, touched);
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, touched: &mut Touched) {
        if unary.operator.is_reference()
            || matches!(
                unary.operator,
                UnaryPrefixOperator::PreIncrement(_) | UnaryPrefixOperator::PreDecrement(_)
            )
        {
            Toucher.walk_expression(unary.operand, touched);
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, touched: &mut Touched) {
        Toucher.walk_expression(unary.operand, touched);
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, touched: &mut Touched) {
        for value in &unset.values {
            Toucher.walk_expression(value, touched);
        }
    }

    fn walk_in_global(&self, global: &'ast Global<'arena>, touched: &mut Touched) {
        Toucher.walk_global(global, touched);
    }

    fn walk_in_static_item(&self, item: &'ast StaticItem<'arena>, touched: &mut Touched) {
        Toucher.walk_static_item(item, touched);
    }

    fn walk_in_indirect_variable(&self, _: &'ast IndirectVariable<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_nested_variable(&self, _: &'ast NestedVariable<'arena>, touched: &mut Touched) {
        touched.everything = true;
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, touched: &mut Touched) {
        Toucher.walk_in_function_call(call, touched);
    }

    fn walk_in_eval_construct(
        &self,
        construct: &'ast EvalConstruct<'arena>,
        touched: &mut Touched,
    ) {
        Toucher.walk_in_eval_construct(construct, touched);
    }

    fn walk_in_include_construct(
        &self,
        construct: &'ast IncludeConstruct<'arena>,
        touched: &mut Touched,
    ) {
        Toucher.walk_in_include_construct(construct, touched);
    }

    fn walk_in_include_once_construct(
        &self,
        construct: &'ast IncludeOnceConstruct<'arena>,
        touched: &mut Touched,
    ) {
        Toucher.walk_in_include_once_construct(construct, touched);
    }

    fn walk_in_require_construct(
        &self,
        construct: &'ast RequireConstruct<'arena>,
        touched: &mut Touched,
    ) {
        Toucher.walk_in_require_construct(construct, touched);
    }

    fn walk_in_require_once_construct(
        &self,
        construct: &'ast RequireOnceConstruct<'arena>,
        touched: &mut Touched,
    ) {
        Toucher.walk_in_require_once_construct(construct, touched);
    }

    fn walk_in_label(&self, label: &'ast Label<'arena>, touched: &mut Touched) {
        Toucher.walk_in_label(label, touched);
    }
}

fn written_by_statement(statement: &Statement<'_>) -> Touched {
    let mut written = Touched::default();
    Writes.walk_statement(statement, &mut written);
    return written;
}

fn touched_by_expression(expression: &Expression<'_>) -> Touched {
    let mut touched = Touched::default();
    Toucher.walk_expression(expression, &mut touched);
    return touched;
}

fn written_by_expression(expression: &Expression<'_>) -> Touched {
    let mut written = Touched::default();
    Writes.walk_expression(expression, &mut written);
    return written;
}

fn guarding(condition: &Expression<'_>, facts: &Facts) -> Facts {
    return facts
        .clone()
        .disturbed(&written_by_expression(condition), false);
}

#[derive(Default)]
struct Nested<'ast, 'arena> {
    depth: usize,
    returns: Vec<&'ast Return<'arena>>,
}

struct Returns;

impl<'ast, 'arena> Walker<'ast, 'arena, Nested<'ast, 'arena>> for Returns {
    fn walk_in_return(&self, statement: &'ast Return<'arena>, nested: &mut Nested<'ast, 'arena>) {
        if nested.depth == 0 {
            nested.returns.push(statement);
        }
    }

    fn walk_in_closure(&self, _: &'ast Closure<'arena>, nested: &mut Nested<'ast, 'arena>) {
        nested.depth = nested.depth.saturating_add(1);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, nested: &mut Nested<'ast, 'arena>) {
        nested.depth = nested.depth.saturating_sub(1);
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, nested: &mut Nested<'ast, 'arena>) {
        nested.depth = nested.depth.saturating_add(1);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, nested: &mut Nested<'ast, 'arena>) {
        nested.depth = nested.depth.saturating_sub(1);
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        nested: &mut Nested<'ast, 'arena>,
    ) {
        nested.depth = nested.depth.saturating_add(1);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        nested: &mut Nested<'ast, 'arena>,
    ) {
        nested.depth = nested.depth.saturating_sub(1);
    }
}

fn returns_in<'ast, 'arena>(statement: &'ast Statement<'arena>) -> Vec<&'ast Return<'arena>> {
    let mut nested = Nested::default();
    Returns.walk_statement(statement, &mut nested);
    return nested.returns;
}

pub(super) const fn inside(span: Span, offset: u32) -> bool {
    return span.start.offset <= offset && offset < span.end.offset;
}

struct Calls;

struct ArgumentAt<'f, 'arena> {
    offset: u32,
    wanted: usize,
    evaluate: &'f dyn Fn(&Expression<'arena>) -> bool,
    found: Option<bool>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, ArgumentAt<'_, 'arena>> for Calls {
    fn walk_in_call(&self, call: &'ast Call<'arena>, state: &mut ArgumentAt<'_, 'arena>) {
        if state.found.is_some() || call.span().start.offset != state.offset {
            return;
        }
        let arguments = match call {
            Call::Function(call) => &call.argument_list,
            Call::Method(call) => &call.argument_list,
            Call::NullSafeMethod(call) => &call.argument_list,
            Call::StaticMethod(call) => &call.argument_list,
        };
        state.found = positional(arguments).and_then(|arguments| {
            return arguments
                .get(state.wanted)
                .map(|value| return (state.evaluate)(value));
        });
    }
}

struct Aliases;

impl<'ast, 'arena> Walker<'ast, 'arena, BTreeSet<Vec<u8>>> for Aliases {
    fn walk_in_unary_prefix(
        &self,
        unary: &'ast UnaryPrefix<'arena>,
        aliased: &mut BTreeSet<Vec<u8>>,
    ) {
        if let Some(name) = variable(unary.operand).filter(|_| return unary.operator.is_reference())
        {
            aliased.insert(name.to_vec());
        }
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        aliased: &mut BTreeSet<Vec<u8>>,
    ) {
        if let Some(name) = variable(assignment.lhs).filter(|_| return is_reference(assignment.rhs))
        {
            aliased.insert(name.to_vec());
        }
    }

    fn walk_in_closure_use_clause_variable(
        &self,
        captured: &'ast ClosureUseClauseVariable<'arena>,
        aliased: &mut BTreeSet<Vec<u8>>,
    ) {
        if captured.ampersand.is_some() {
            aliased.insert(captured.variable.name.to_vec());
        }
    }

    fn walk_in_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        aliased: &mut BTreeSet<Vec<u8>>,
    ) {
        if parameter.ampersand.is_some() {
            aliased.insert(parameter.variable.name.to_vec());
        }
    }

    fn walk_in_global(&self, global: &'ast Global<'arena>, aliased: &mut BTreeSet<Vec<u8>>) {
        for declared in &global.variables {
            if let Variable::Direct(direct) = declared {
                aliased.insert(direct.name.to_vec());
            }
        }
    }

    fn walk_in_static_abstract_item(
        &self,
        item: &'ast StaticAbstractItem<'arena>,
        aliased: &mut BTreeSet<Vec<u8>>,
    ) {
        aliased.insert(item.variable.name.to_vec());
    }

    fn walk_in_static_concrete_item(
        &self,
        item: &'ast StaticConcreteItem<'arena>,
        aliased: &mut BTreeSet<Vec<u8>>,
    ) {
        aliased.insert(item.variable.name.to_vec());
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Gap {
    Return(u32),
    FallsThrough,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Ending {
    Returns,
    MayFallThrough,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Goal {
    Returns,
    Loop(u32),
    Argument { offset: u32, argument: usize },
}

#[derive(Debug, Clone, Copy)]
pub(super) enum Enclosing<'ast, 'arena> {
    Method(&'ast Method<'arena>),
    Function(&'ast Function<'arena>),
    Closure(&'ast Closure<'arena>),
}

impl<'ast, 'arena> Enclosing<'ast, 'arena> {
    fn statements(self) -> Option<&'ast [Statement<'arena>]> {
        return match self {
            Self::Method(method) => match &method.body {
                MethodBody::Concrete(block) => Some(block.statements.as_slice()),
                MethodBody::Abstract(_) => None,
            },
            Self::Function(function) => Some(function.body.statements.as_slice()),
            Self::Closure(closure) => Some(closure.body.statements.as_slice()),
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Reached {
    NonEmpty(Option<Vec<FunctionId>>),
    Entered(Option<Check>),
    MaybeEmpty(Option<Why>),
    Unfollowed,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Why {
    Ungrouped(Ungrouped),
    Keys(KeyGap),
}

struct Flow {
    reachable: bool,
    facts: Facts,
}

#[derive(Debug, Clone, Copy)]
enum Test<'a> {
    Count(&'a [u8], Holder),
    Empty(&'a [u8], Holder),
    NotEmpty(&'a [u8], Holder),
}

pub(super) fn builtin(
    call: &FunctionCall<'_>,
    names: &ResolvedNames<'_>,
    metadata: &CodebaseMetadata,
) -> Option<Vec<u8>> {
    let Expression::Identifier(identifier) = call.function else {
        return None;
    };
    return [names.get(identifier), identifier.value()]
        .into_iter()
        .find(|candidate| return metadata.get_function(candidate).is_some())
        .map(<[u8]>::to_ascii_lowercase);
}

pub(super) fn positional<'e, 'arena>(
    arguments: &'e ArgumentList<'arena>,
) -> Option<Vec<&'e Expression<'arena>>> {
    return arguments
        .arguments
        .iter()
        .map(|argument| {
            return match argument {
                Argument::Positional(positional) if positional.ellipsis.is_none() => {
                    Some(positional.value)
                }
                Argument::Positional(_) | Argument::Named(_) => None,
            };
        })
        .collect();
}

pub(super) fn integer(expression: &Expression<'_>, artifacts: &AnalysisArtifacts) -> Option<i64> {
    return match bare(expression) {
        Expression::Literal(Literal::Integer(literal)) => literal
            .value
            .and_then(|value| return i64::try_from(value).ok()),
        Expression::UnaryPrefix(unary) => match unary.operator {
            UnaryPrefixOperator::Negation(_) => integer(unary.operand, artifacts)?.checked_neg(),
            UnaryPrefixOperator::Plus(_) => integer(unary.operand, artifacts),
            _ => None,
        },
        Expression::Access(Access::ClassConstant(access)) if early_bound(access) => artifacts
            .get_expression_type(access)
            .and_then(TUnion::get_single_literal_int_value),
        _ => None,
    };
}

const fn early_bound(access: &ClassConstantAccess<'_>) -> bool {
    return matches!(access.constant, ClassLikeConstantSelector::Identifier(_))
        && matches!(
            access.class,
            Expression::Self_(_) | Expression::Parent(_) | Expression::Identifier(_)
        );
}

fn array(union: &TUnion) -> bool {
    return !union.types.is_empty()
        && union
            .types
            .iter()
            .all(|atomic| return matches!(atomic, TAtomic::Array(_)));
}

fn plain_property(
    metadata: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
    property: &PropertyAccess<'_>,
) -> bool {
    let Some(name) = member(&property.property) else {
        return false;
    };
    let Some(object) = artifacts.get_expression_type(property.object) else {
        return false;
    };
    if object.types.is_empty() {
        return false;
    }
    let mut name = name.to_vec();
    name.insert(0, b'$');
    return object.types.iter().all(|atomic| {
        let TAtomic::Object(TObject::Named(named)) = atomic else {
            return false;
        };
        return metadata
            .get_declaring_property(named.name.as_bytes(), &name)
            .is_some_and(|property| {
                return property.read_visibility.is_public() && property.hooks.is_empty();
            });
    });
}

fn empty_array(expression: &Expression<'_>) -> bool {
    return match bare(expression) {
        Expression::Array(array) => array.elements.is_empty(),
        Expression::LegacyArray(array) => array.elements.is_empty(),
        _ => false,
    };
}

fn number(expression: &Expression<'_>, facts: &Facts) -> Option<Bound> {
    return match bare(expression) {
        Expression::Literal(Literal::Integer(literal)) => literal
            .value
            .and_then(|value| return i64::try_from(value).ok())
            .map(Bound::single),
        Expression::Variable(Variable::Direct(direct)) => facts.integers.get(direct.name).copied(),
        Expression::UnaryPrefix(unary) => match unary.operator {
            UnaryPrefixOperator::Negation(_) => number(unary.operand, facts).map(|bound| {
                return Bound {
                    min: bound.max.saturating_neg(),
                    max: bound.min.saturating_neg(),
                };
            }),
            UnaryPrefixOperator::Plus(_) => number(unary.operand, facts),
            _ => None,
        },
        Expression::Binary(binary) => {
            let left = number(binary.lhs, facts);
            let right = number(binary.rhs, facts);
            if let (Some(left), Some(right)) = (left, right) {
                return match binary.operator {
                    BinaryOperator::Subtraction(_) => Some(left.subtract(right)),
                    BinaryOperator::Addition(_) => Some(left.add(right)),
                    BinaryOperator::Multiplication(_) => left.multiply(right),
                    _ => None,
                };
            }
            if !matches!(binary.operator, BinaryOperator::Subtraction(_)) {
                return None;
            }
            let (Some(minuend), Some(subtrahend)) = (variable(binary.lhs), variable(binary.rhs))
            else {
                return None;
            };
            let (subtrahend, minuend) = (
                Term::Variable(subtrahend.to_vec()),
                Term::Variable(minuend.to_vec()),
            );
            return facts
                .relations
                .iter()
                .find(|relation| {
                    return relation.less == subtrahend && relation.more == minuend;
                })
                .map(|relation| {
                    return if relation.strict {
                        Bound::at_least(1)
                    } else {
                        Bound::at_least(0)
                    };
                });
        }
        _ => None,
    };
}

fn initializer(r#for: &For<'_>, name: &[u8], facts: &Facts) -> Option<Bound> {
    for initialization in r#for.initializations.iter().rev() {
        let Expression::Assignment(assignment) = bare(initialization) else {
            return None;
        };
        if !assignment.operator.is_assign() {
            return None;
        }
        match variable(assignment.lhs) {
            Some(assigned) if assigned == name => return number(assignment.rhs, facts),
            Some(_) => {}
            None => return None,
        }
    }
    return None;
}

fn entered_by(r#for: &For<'_>, facts: &Facts) -> Option<Entered> {
    let [condition] = r#for.conditions.as_slice() else {
        return None;
    };
    let Expression::Binary(binary) = bare(condition) else {
        return None;
    };
    let comparison = Comparison::of(&binary.operator)?;
    let (side, counter) = match (variable(binary.lhs), variable(binary.rhs)) {
        (Some(left), Some(right)) => {
            if initializer(r#for, left, facts).is_some() {
                (Side::Left, left)
            } else if initializer(r#for, right, facts).is_some() {
                (Side::Right, right)
            } else {
                return None;
            }
        }
        (Some(left), None) => (Side::Left, left),
        (None, Some(right)) => (Side::Right, right),
        (None, None) => return None,
    };
    let start = number(
        match side {
            Side::Left => binary.lhs,
            Side::Right => binary.rhs,
        },
        facts,
    )
    .or_else(|| return initializer(r#for, counter, facts))?;
    let (left, right) = match side {
        Side::Left => (start, number(binary.rhs, facts)?),
        Side::Right => (number(binary.lhs, facts)?, start),
    };
    return entered(left, comparison, right);
}

fn entered(left: Bound, comparison: Comparison, right: Bound) -> Option<Entered> {
    if left.holds(comparison, right) != Some(true) {
        return None;
    }
    return Some(match (left.exact(), right.exact()) {
        (Some(left), Some(right)) => Entered::Constant(Check {
            left,
            comparison,
            right,
        }),
        _ => Entered::Derived,
    });
}

const fn against(comparison: Comparison, value: i64, side: Side) -> Option<Bound> {
    let comparison = match side {
        Side::Left => comparison,
        Side::Right => comparison.flip(),
    };
    return match comparison {
        Comparison::Less => Some(Bound::at_most(value.saturating_sub(1))),
        Comparison::AtMost => Some(Bound::at_most(value)),
        Comparison::Greater => Some(Bound::at_least(value.saturating_add(1))),
        Comparison::AtLeast => Some(Bound::at_least(value)),
        Comparison::Equal | Comparison::Identical => Some(Bound::single(value)),
        Comparison::NotEqual | Comparison::NotIdentical => None,
    };
}

fn has_element<'a, 'arena: 'a>(
    mut elements: impl Iterator<Item = &'a ArrayElement<'arena>>,
) -> bool {
    return elements.any(|element| {
        return matches!(element, ArrayElement::KeyValue(_) | ArrayElement::Value(_));
    });
}

fn ends(expression: &Expression<'_>) -> bool {
    return matches!(
        bare(expression),
        Expression::Throw(_) | Expression::Construct(Construct::Exit(_) | Construct::Die(_))
    );
}

pub(super) const fn member<'a>(selector: &ClassLikeMemberSelector<'a>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        _ => None,
    };
}

pub(super) fn one_of(name: &[u8], names: &[&[u8]]) -> bool {
    return names
        .iter()
        .any(|wanted| return name.eq_ignore_ascii_case(wanted));
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
enum Entered {
    #[default]
    Unproven,
    Constant(Check),
    Derived,
}

#[derive(Default)]
enum Source {
    #[default]
    Unknown,
    Direct,
    Through(Vec<FunctionId>),
}

pub(super) struct Prover<'p, 'arena> {
    pub(super) metadata: &'p CodebaseMetadata,
    pub(super) names: &'p ResolvedNames<'arena>,
    pub(super) artifacts: &'p AnalysisArtifacts,
    aliased: BTreeSet<Vec<u8>>,
    goal: Goal,
    reached: Cell<Option<bool>>,
    sourced: RefCell<Source>,
    entered: Cell<Entered>,
    ungrouped: RefCell<Option<Ungrouped>>,
    keyed: RefCell<Option<KeyGap>>,
    unread: RefCell<BTreeMap<Vec<u8>, KeyGap>>,
    keys: Option<(&'p dyn Evaluate, Option<Word>)>,
    composes: Option<&'p dyn Composes<'arena>>,
    seed: Option<Vec<u8>>,
}

pub(super) trait Composes<'arena> {
    fn callees(&self, expression: &Expression<'arena>) -> Option<Vec<FunctionId>>;
    fn needed(&self, ids: &[FunctionId]);
    fn proven(&self, id: FunctionId) -> bool;
}

impl<'p, 'arena> Prover<'p, 'arena> {
    pub(super) const fn new(
        metadata: &'p CodebaseMetadata,
        names: &'p ResolvedNames<'arena>,
        artifacts: &'p AnalysisArtifacts,
    ) -> Self {
        return Self {
            metadata,
            names,
            artifacts,
            aliased: BTreeSet::new(),
            goal: Goal::Returns,
            reached: Cell::new(None),
            sourced: RefCell::new(Source::Unknown),
            entered: Cell::new(Entered::Unproven),
            ungrouped: RefCell::new(None),
            keyed: RefCell::new(None),
            unread: RefCell::new(BTreeMap::new()),
            keys: None,
            composes: None,
            seed: None,
        };
    }

    pub(super) fn with_keys(mut self, keys: &'p dyn Evaluate, class: Option<Word>) -> Self {
        self.keys = Some((keys, class));
        return self;
    }

    pub(super) fn with_composes(mut self, composes: &'p dyn Composes<'arena>) -> Self {
        self.composes = Some(composes);
        return self;
    }

    pub(super) fn with_seed(mut self, seed: &[u8]) -> Self {
        self.seed = Some(seed.to_vec());
        return self;
    }

    pub(super) fn argument<'ast>(
        mut self,
        body: Enclosing<'ast, 'arena>,
        offset: u32,
        argument: usize,
    ) -> bool {
        let Some(statements) = body.statements() else {
            return false;
        };
        let mut aliased = BTreeSet::new();
        match body {
            Enclosing::Method(method) => Aliases.walk_method(method, &mut aliased),
            Enclosing::Function(function) => Aliases.walk_function(function, &mut aliased),
            Enclosing::Closure(closure) => Aliases.walk_closure(closure, &mut aliased),
        }
        self.aliased = aliased;
        self.goal = Goal::Argument { offset, argument };
        let walked = self
            .statements(
                statements,
                Flow {
                    reachable: true,
                    facts: Facts::default(),
                },
            )
            .is_ok();
        return walked && self.reached.get() == Some(true);
    }

    fn invoked(&self, expression: &Expression<'arena>) -> Option<Vec<FunctionId>> {
        let composes = self.composes?;
        let callees = composes.callees(expression)?;
        if callees.is_empty() {
            return None;
        }
        composes.needed(&callees);
        return Some(callees);
    }

    fn invoked_all(&self, expression: &Expression<'arena>) -> bool {
        let Some(callees) = self.invoked(expression) else {
            return false;
        };
        let Some(composes) = self.composes else {
            return false;
        };
        return callees.iter().all(|id| return composes.proven(*id));
    }

    pub(super) fn chunk(&self, receiver: &Expression<'arena>, classes: Vec<Word>) -> Option<Value> {
        let (keys, class) = self.keys?;
        let bound = |_: &[u8]| return None;
        let here = Here {
            names: self.names,
            artifacts: self.artifacts,
            class,
            bound: &bound,
        };
        return Some(Value::Rows(std::sync::Arc::new(
            keys.chunked(&here, receiver, classes),
        )));
    }

    fn bound(&self, facts: &Facts, name: &[u8]) -> Option<Value> {
        return facts
            .non_empty
            .get(name)
            .and_then(|fact| return fact.value.clone())
            .or_else(|| {
                return self
                    .unread
                    .borrow()
                    .get(name)
                    .map(|gap| return Value::Unknown(Some(gap.clone())));
            });
    }

    fn evaluated(&self, expression: &Expression<'arena>, facts: &Facts) -> Option<Value> {
        let (keys, class) = self.keys?;
        let bound = |name: &[u8]| return self.bound(facts, name);
        let here = Here {
            names: self.names,
            artifacts: self.artifacts,
            class,
            bound: &bound,
        };
        return Some(keys.evaluated(&here, expression));
    }

    fn valued(&self, expression: &Expression<'arena>, facts: &Facts) -> Option<Value> {
        return self
            .evaluated(expression, facts)
            .filter(|value| return value.kind().is_some());
    }

    fn queried(&self, call: &MethodCall<'arena>, facts: &Facts) -> bool {
        let Some((keys, class)) = self.keys else {
            return false;
        };
        if !member(&call.method).is_some_and(Keys::terminal) {
            return false;
        }
        let bound = |name: &[u8]| return self.bound(facts, name);
        let here = Here {
            names: self.names,
            artifacts: self.artifacts,
            class,
            bound: &bound,
        };
        return match keys.found(&here, call) {
            Ok(()) => true,
            Err(gap) => {
                self.keyed.borrow_mut().get_or_insert(gap);
                false
            }
        };
    }

    pub(super) fn method(mut self, method: &Method<'arena>, ending: Ending) -> Result<(), Gap> {
        let MethodBody::Concrete(block) = &method.body else {
            return Err(Gap::FallsThrough);
        };
        let mut aliased = BTreeSet::new();
        Aliases.walk_method(method, &mut aliased);
        self.aliased = aliased;
        let flow = self.statements(
            block.statements.as_slice(),
            Flow {
                reachable: true,
                facts: Facts::default(),
            },
        )?;
        if flow.reachable && ending == Ending::MayFallThrough {
            return Err(Gap::FallsThrough);
        }
        return Ok(());
    }

    pub(super) fn body<'ast>(mut self, body: Enclosing<'ast, 'arena>, target: u32) -> Reached {
        let Some(statements) = body.statements() else {
            return Reached::Unfollowed;
        };
        let mut aliased = BTreeSet::new();
        match body {
            Enclosing::Method(method) => Aliases.walk_method(method, &mut aliased),
            Enclosing::Function(function) => Aliases.walk_function(function, &mut aliased),
            Enclosing::Closure(closure) => Aliases.walk_closure(closure, &mut aliased),
        }
        self.aliased = aliased;
        self.goal = Goal::Loop(target);
        let facts = self.seed.as_deref().map_or_else(Facts::default, |seed| {
            return self.seeded(seed, Holder::Array, None, None);
        });
        let walked = self
            .statements(
                statements,
                Flow {
                    reachable: true,
                    facts,
                },
            )
            .is_ok();
        if walked {
            match self.entered.get() {
                Entered::Constant(check) => return Reached::Entered(Some(check)),
                Entered::Derived => return Reached::Entered(None),
                Entered::Unproven => {}
            }
        }
        return match self.reached.get() {
            Some(true) if walked => {
                Reached::NonEmpty(match std::mem::take(&mut *self.sourced.borrow_mut()) {
                    Source::Through(ids) => Some(ids),
                    Source::Direct | Source::Unknown => None,
                })
            }
            Some(_) => Reached::MaybeEmpty(None),
            None => Reached::Unfollowed,
        };
    }

    pub(super) fn callback(
        &mut self,
        closure: &Closure<'arena>,
        parameter: &[u8],
        rows: Option<TUnion>,
        chunk: Option<Value>,
        target: u32,
    ) -> Reached {
        let mut aliased = BTreeSet::new();
        Aliases.walk_closure(closure, &mut aliased);
        self.aliased = aliased;
        self.goal = Goal::Loop(target);
        let walked = self
            .statements(
                closure.body.statements.as_slice(),
                Flow {
                    reachable: true,
                    facts: self.seeded(parameter, Holder::Collection, rows, chunk),
                },
            )
            .is_ok();
        if walked {
            match self.entered.get() {
                Entered::Constant(check) => return Reached::Entered(Some(check)),
                Entered::Derived => return Reached::Entered(None),
                Entered::Unproven => {}
            }
        }
        return match self.reached.get() {
            Some(true) if walked => {
                Reached::NonEmpty(match std::mem::take(&mut *self.sourced.borrow_mut()) {
                    Source::Through(ids) => Some(ids),
                    Source::Direct | Source::Unknown => None,
                })
            }
            Some(_) => Reached::MaybeEmpty(
                self.keyed
                    .take()
                    .map(Why::Keys)
                    .or_else(|| return self.ungrouped.take().map(Why::Ungrouped)),
            ),
            None => Reached::Unfollowed,
        };
    }

    fn statements(&self, statements: &[Statement<'arena>], flow: Flow) -> Result<Flow, Gap> {
        let mut flow = flow;
        for statement in statements {
            flow = self.statement(statement, flow)?;
        }
        return Ok(flow);
    }

    fn statement(&self, statement: &Statement<'arena>, flow: Flow) -> Result<Flow, Gap> {
        let Flow { reachable, facts } = flow;
        let facts = if reachable { facts } else { Facts::default() };
        if let (Goal::Loop(target), Statement::Foreach(foreach)) = (self.goal, statement)
            && foreach.span().start.offset == target
        {
            self.ungrouped.take();
            self.keyed.take();
            let non_empty = reachable && self.non_empty(foreach.expression, &facts);
            self.reached.set(Some(non_empty));
            if non_empty {
                let through = variable(foreach.expression)
                    .and_then(|name| return facts.non_empty.get(name))
                    .and_then(|fact| return fact.through.clone());
                *self.sourced.borrow_mut() = through.map_or(Source::Direct, Source::Through);
            }
        }
        if let (Goal::Loop(target), Statement::For(r#for)) = (self.goal, statement)
            && r#for.span().start.offset == target
            && reachable
            && let Some(entered) = entered_by(r#for, &facts)
        {
            self.entered.set(entered);
        }
        if let Goal::Argument { offset, argument } = self.goal
            && reachable
            && inside(statement.span(), offset)
        {
            let evaluate = |value: &Expression<'arena>| return self.non_empty(value, &facts);
            let mut at = ArgumentAt {
                offset,
                wanted: argument,
                evaluate: &evaluate,
                found: None,
            };
            Calls.walk_statement(statement, &mut at);
            if let Some(found) = at.found {
                self.reached.set(Some(found));
            }
        }
        let contains = match self.goal {
            Goal::Loop(target) => {
                statement.span().start.offset < target && target < statement.span().end.offset
            }
            Goal::Argument { offset, .. } => inside(statement.span(), offset),
            Goal::Returns => false,
        };
        if reachable && contains {
            self.descend(statement, &facts)?;
        }
        return match statement {
            Statement::Return(returned) => {
                self.returned(returned, &facts)?;
                Ok(Flow {
                    reachable: false,
                    facts,
                })
            }
            Statement::Expression(statement) => Ok(Flow {
                reachable: reachable && !ends(statement.expression),
                facts: self.assigned(statement.expression, facts),
            }),
            Statement::Block(block) => {
                self.statements(block.statements.as_slice(), Flow { reachable, facts })
            }
            Statement::If(conditional) => self.branches(conditional, Flow { reachable, facts }),
            Statement::Label(_) => Ok(Flow {
                reachable: true,
                facts: Facts::default(),
            }),
            Statement::Goto(_) | Statement::Continue(_) | Statement::Break(_) => Ok(Flow {
                reachable: false,
                facts,
            }),
            _ => {
                let written = written_by_statement(statement);
                let facts = if written.labels {
                    Facts::default()
                } else {
                    facts.disturbed(&written, self.effectful(statement))
                };
                for returned in returns_in(statement) {
                    self.returned(returned, &facts)?;
                }
                Ok(Flow {
                    reachable: reachable || written.labels,
                    facts,
                })
            }
        };
    }

    fn effectful(&self, statement: &Statement<'arena>) -> bool {
        let mut effected = Effected {
            metadata: Some(self.metadata),
            artifacts: Some(self.artifacts),
            ..Effected::default()
        };
        Effects.walk_statement(statement, &mut effected);
        return effected.effectful
            || effected.iterated.iter().any(|iterated| {
                return !self
                    .artifacts
                    .get_expression_type(iterated)
                    .is_some_and(|union| return self.holder_of(union).is_some());
            });
    }

    fn descend(&self, statement: &Statement<'arena>, facts: &Facts) -> Result<(), Gap> {
        let body: &[Statement<'arena>] = match statement {
            Statement::Try(attempt) => {
                self.statements(
                    attempt.block.statements.as_slice(),
                    Flow {
                        reachable: true,
                        facts: facts.clone(),
                    },
                )?;
                return Ok(());
            }
            Statement::Foreach(foreach) => match &foreach.body {
                ForeachBody::Statement(body) => slice::from_ref(*body),
                ForeachBody::ColonDelimited(body) => body.statements.as_slice(),
            },
            Statement::For(r#for) => match &r#for.body {
                ForBody::Statement(body) => slice::from_ref(*body),
                ForBody::ColonDelimited(body) => body.statements.as_slice(),
            },
            Statement::While(r#while) => match &r#while.body {
                WhileBody::Statement(body) => slice::from_ref(*body),
                WhileBody::ColonDelimited(body) => body.statements.as_slice(),
            },
            Statement::DoWhile(r#do) => slice::from_ref(r#do.statement),
            _ => return Ok(()),
        };
        let written = written_by_statement(statement);
        let invariant = if written.labels {
            Facts::default()
        } else {
            facts.clone().disturbed(&written, self.effectful(statement))
        };
        self.statements(
            body,
            Flow {
                reachable: true,
                facts: invariant,
            },
        )?;
        return Ok(());
    }

    fn branches(&self, conditional: &If<'arena>, flow: Flow) -> Result<Flow, Gap> {
        let (clauses, otherwise): (Vec<(&Expression<'arena>, &[Statement<'arena>])>, _) =
            match &conditional.body {
                IfBody::Statement(body) => (
                    body.else_if_clauses
                        .iter()
                        .map(|clause| return (clause.condition, slice::from_ref(clause.statement)))
                        .collect(),
                    body.else_clause
                        .as_ref()
                        .map(|clause| return slice::from_ref(clause.statement)),
                ),
                IfBody::ColonDelimited(body) => (
                    body.else_if_clauses
                        .iter()
                        .map(|clause| return (clause.condition, clause.statements.as_slice()))
                        .collect(),
                    body.else_clause
                        .as_ref()
                        .map(|clause| return clause.statements.as_slice()),
                ),
            };
        let first = match &conditional.body {
            IfBody::Statement(body) => slice::from_ref(body.statement),
            IfBody::ColonDelimited(body) => body.statements.as_slice(),
        };
        let mut rest = flow;
        let mut exits = Vec::with_capacity(clauses.len().saturating_add(2));
        for (condition, body) in std::iter::once((conditional.condition, first)).chain(clauses) {
            let before = rest.facts;
            let facts = self.after(condition, before.clone());
            let guarding = guarding(condition, &before);
            exits.push(self.statements(
                body,
                Flow {
                    reachable: rest.reachable,
                    facts: facts.clone().with(self.when(condition, true, &guarding)),
                },
            )?);
            rest = Flow {
                reachable: rest.reachable,
                facts: facts.with(self.when(condition, false, &guarding)),
            };
        }
        exits.push(match otherwise {
            Some(body) => self.statements(body, rest)?,
            None => rest,
        });
        let mut live = exits.into_iter().filter(|exit| return exit.reachable);
        let Some(first) = live.next() else {
            return Ok(Flow {
                reachable: false,
                facts: Facts::default(),
            });
        };
        let facts = live.fold(first.facts, |met, exit| return met.meet(&exit.facts));
        return Ok(Flow {
            reachable: true,
            facts,
        });
    }

    fn returned(&self, returned: &Return<'arena>, facts: &Facts) -> Result<(), Gap> {
        if matches!(self.goal, Goal::Loop(_) | Goal::Argument { .. }) {
            return Ok(());
        }
        if returned
            .value
            .is_some_and(|value| return self.non_empty(value, facts))
        {
            return Ok(());
        }
        return Err(Gap::Return(returned.span().start.offset));
    }

    fn after(&self, expression: &Expression<'arena>, facts: Facts) -> Facts {
        return facts.disturbed(
            &written_by_expression(expression),
            !self.effect_free(expression),
        );
    }

    fn assigned(&self, expression: &Expression<'arena>, facts: Facts) -> Facts {
        let Expression::Assignment(assignment) = bare(expression) else {
            return self.after(expression, facts);
        };
        let evaluated = assignment
            .operator
            .is_assign()
            .then(|| return self.evaluated(assignment.rhs, &facts))
            .flatten();
        if let Some(name) = variable(assignment.lhs) {
            let gap = evaluated.clone().and_then(Value::gap);
            let mut unread = self.unread.borrow_mut();
            if let Some(gap) = gap {
                unread.insert(name.to_vec(), gap);
            } else {
                unread.remove(name);
            }
        }
        let valued = evaluated.filter(|value| return value.kind().is_some());
        let proven = assignment.operator.is_assign()
            && (valued.is_some() || self.non_empty(assignment.rhs, &facts));
        let number = assignment
            .operator
            .is_assign()
            .then(|| return number(assignment.rhs, &facts))
            .flatten();
        let mut after = self.after(expression, facts);
        if let (true, Some(name), Some(source)) = (
            assignment.operator.is_assign(),
            variable(assignment.lhs),
            self.preserving(assignment.rhs),
        ) {
            after = after.counted(name, &source);
        }
        if let (true, Some(name), Some(bound)) = (
            assignment.operator.is_assign(),
            variable(assignment.lhs),
            number,
        ) {
            after.integers.insert(name.to_vec(), bound);
        }
        let holder = match valued.as_ref().and_then(Value::kind) {
            Some(Kind::Array) => Some(Holder::Array),
            Some(Kind::Collection) => Some(Holder::Collection),
            None => self.holder(assignment.rhs),
        };
        let (true, Some(name), Some(holder)) = (proven, variable(assignment.lhs), holder) else {
            return after;
        };
        let through = self.invoked(assignment.rhs);
        let mut seeded = self.seeded(name, holder, None, valued);
        if let Some(through) = through {
            for fact in seeded.non_empty.values_mut() {
                fact.through = Some(through.clone());
            }
        }
        return after.with(seeded);
    }

    fn preserving(&self, expression: &Expression<'arena>) -> Option<Vec<u8>> {
        let Expression::Call(Call::Function(call)) = bare(expression) else {
            return None;
        };
        let name = self.called(call)?;
        let arguments = positional(&call.argument_list)?;
        return match (name.as_slice(), arguments.as_slice()) {
            (b"array_values" | b"array_keys", [array]) => variable(array).map(<[u8]>::to_vec),
            (b"array_map", [callback, array]) if self.effect_free(callback) => {
                variable(array).map(<[u8]>::to_vec)
            }
            _ => None,
        };
    }

    fn holder(&self, expression: &Expression<'arena>) -> Option<Holder> {
        return self.holder_of(self.artifacts.get_expression_type(expression)?);
    }

    fn holder_of(&self, union: &TUnion) -> Option<Holder> {
        if array(union) {
            return Some(Holder::Array);
        }
        return self.trusted(union).then_some(Holder::Collection);
    }

    fn declared_in_trusted(&self, class: &[u8], methods: &[&[u8]]) -> bool {
        return methods.iter().all(|method| {
            return self
                .metadata
                .get_declaring_method_class(class, method)
                .is_some_and(|declaring| {
                    return one_of(declaring.as_bytes(), &TRUSTED);
                });
        });
    }

    pub(super) fn trusted_class(&self, class: &[u8]) -> bool {
        return self.metadata.is_instance_of(class, COLLECTION)
            && self.declared_in_trusted(class, &PRIMITIVES);
    }

    fn classes(union: &TUnion) -> Option<Vec<&[u8]>> {
        if union.types.is_empty() {
            return None;
        }
        return union
            .types
            .iter()
            .map(|atomic| {
                return match atomic {
                    TAtomic::Object(TObject::Named(named)) => Some(named.name.as_bytes()),
                    _ => None,
                };
            })
            .collect();
    }

    fn lineage(&self, union: &TUnion, each: impl Fn(&[u8]) -> bool) -> bool {
        return Self::classes(union).is_some_and(|classes| {
            return classes.into_iter().all(|class| {
                return each(class)
                    && self
                        .metadata
                        .all_class_like_descendants
                        .get(&ascii_lowercase_word(class))
                        .into_iter()
                        .flatten()
                        .all(|descendant| return each(descendant.as_bytes()));
            });
        });
    }

    pub(super) fn keeps_framework(&self, union: &TUnion, method: &[u8]) -> bool {
        return self.lineage(union, |class| {
            return self.declared_in_trusted(class, &[method]);
        });
    }

    pub(super) fn trusted(&self, union: &TUnion) -> bool {
        return self.lineage(union, |class| return self.trusted_class(class));
    }

    fn array_like(&self, union: &TUnion) -> bool {
        return union.types.is_empty()
            || union.types.iter().any(|atomic| {
                return match atomic {
                    TAtomic::Scalar(_) | TAtomic::Null | TAtomic::Object(TObject::Enum(_)) => false,
                    TAtomic::Object(TObject::Named(named)) => ARRAYISH.iter().any(|arrayish| {
                        return self
                            .metadata
                            .is_instance_of(named.name.as_bytes(), arrayish);
                    }),
                    _ => true,
                };
            });
    }

    fn grouped(&self, rows: &TUnion, key: &str) -> Result<(), Ungrouped> {
        let unread = || {
            return Ungrouped::Rows {
                key: key.to_owned(),
            };
        };
        let classes = Self::classes(rows).ok_or_else(unread)?;
        let lineage: Vec<&[u8]> = classes
            .into_iter()
            .flat_map(|class| {
                let descendants = self
                    .metadata
                    .all_class_like_descendants
                    .get(&ascii_lowercase_word(class))
                    .into_iter()
                    .flatten()
                    .map(|descendant| return descendant.as_bytes());
                return std::iter::once(class).chain(descendants);
            })
            .collect();
        for class in lineage {
            if class.eq_ignore_ascii_case(DATABASE_ROW) {
                continue;
            }
            let model = self
                .metadata
                .get_class_like(class)
                .filter(|_| return self.metadata.is_instance_of(class, MODEL))
                .ok_or_else(unread)?
                .original_name;
            let scalar = match model_attribute(self.metadata, model, key) {
                Attribute::Raw => true,
                Attribute::Typed(union) => !self.array_like(&union),
                Attribute::Unknown => false,
            };
            if !scalar {
                return Err(Ungrouped::Attribute {
                    model: model.to_string(),
                    key: key.to_owned(),
                });
            }
        }
        return Ok(());
    }

    fn keeps(&self, call: &MethodCall<'arena>, facts: &Facts) -> bool {
        let Some(method) = member(&call.method) else {
            return false;
        };
        if one_of(method, &PRESERVING) {
            return true;
        }
        if !one_of(method, &KEYING) {
            return false;
        }
        let retrieving = self
            .artifacts
            .get_expression_type(call.object)
            .is_some_and(|union| {
                return self.lineage(union, |class| {
                    return self.declared_in_trusted(class, &[method])
                        && self.declared_in_trusted(class, &RETRIEVING);
                });
            });
        if !retrieving {
            return false;
        }
        if !method.eq_ignore_ascii_case(GROUP_BY) {
            return true;
        }
        let Some(key) = positional(&call.argument_list)
            .and_then(|arguments| return arguments.first().copied())
            .and_then(|key| return string_literal(bare(key)))
            .filter(|key| return !key.contains(NESTED_KEY))
        else {
            return false;
        };
        let rows = variable(call.object)
            .and_then(|name| return facts.non_empty.get(name))
            .and_then(|fact| return fact.rows.as_ref());
        let grouped = rows.map_or_else(
            || {
                return Err(Ungrouped::Rows { key: key.clone() });
            },
            |rows| return self.grouped(rows, &key),
        );
        return match grouped {
            Ok(()) => true,
            Err(ungrouped) => {
                self.ungrouped.borrow_mut().get_or_insert(ungrouped);
                false
            }
        };
    }

    fn called(&self, call: &FunctionCall<'arena>) -> Option<Vec<u8>> {
        return builtin(call, self.names, self.metadata);
    }

    fn tested(&self, expression: &Expression<'arena>) -> Option<Test<'arena>> {
        return match bare(expression) {
            Expression::Construct(Construct::Empty(construct)) => {
                let name = variable(construct.value)?;
                (self.holder(construct.value) == Some(Holder::Array))
                    .then_some(Test::Empty(name, Holder::Array))
            }
            Expression::Call(Call::Function(call)) => {
                let name = self.called(call)?;
                let arguments = positional(&call.argument_list)?;
                let [counted] = arguments.as_slice() else {
                    return None;
                };
                let holder = self.holder(counted)?;
                (name == b"count").then_some(Test::Count(variable(counted)?, holder))
            }
            Expression::Call(Call::Method(call)) => {
                let name = variable(call.object)?;
                if !call.argument_list.arguments.is_empty()
                    || self.holder(call.object) != Some(Holder::Collection)
                {
                    return None;
                }
                let method = member(&call.method)?;
                if method.eq_ignore_ascii_case(b"isEmpty") {
                    Some(Test::Empty(name, Holder::Collection))
                } else if method.eq_ignore_ascii_case(b"isNotEmpty") {
                    Some(Test::NotEmpty(name, Holder::Collection))
                } else if method.eq_ignore_ascii_case(b"count") {
                    Some(Test::Count(name, Holder::Collection))
                } else {
                    None
                }
            }
            _ => None,
        };
    }

    fn effect_free(&self, expression: &Expression<'arena>) -> bool {
        return match expression {
            Expression::Literal(_)
            | Expression::MagicConstant(_)
            | Expression::ConstantAccess(_)
            | Expression::Identifier(_)
            | Expression::Closure(_)
            | Expression::ArrowFunction(_)
            | Expression::Self_(_)
            | Expression::Static(_)
            | Expression::Parent(_)
            | Expression::Variable(Variable::Direct(_)) => true,
            Expression::Access(Access::ClassConstant(access)) => self.effect_free(access.class),
            Expression::Access(Access::Property(property)) => {
                plain_property(self.metadata, self.artifacts, property)
            }
            Expression::Parenthesized(inner) => self.effect_free(inner.expression),
            Expression::Array(array) => self.elements_effect_free(array.elements.iter()),
            Expression::LegacyArray(array) => self.elements_effect_free(array.elements.iter()),
            Expression::UnaryPrefix(unary) => {
                matches!(
                    unary.operator,
                    UnaryPrefixOperator::Not(_)
                        | UnaryPrefixOperator::Negation(_)
                        | UnaryPrefixOperator::Plus(_)
                        | UnaryPrefixOperator::BitwiseNot(_)
                ) && self.effect_free(unary.operand)
            }
            Expression::Binary(binary) => {
                !matches!(binary.operator, BinaryOperator::StringConcat(_))
                    && self.effect_free(binary.lhs)
                    && self.effect_free(binary.rhs)
            }
            Expression::Conditional(conditional) => {
                self.effect_free(conditional.condition)
                    && conditional
                        .then
                        .is_none_or(|then| return self.effect_free(then))
                    && self.effect_free(conditional.r#else)
            }
            Expression::Assignment(assignment) => {
                assignment.operator.is_assign()
                    && variable(assignment.lhs).is_some()
                    && self.effect_free(assignment.rhs)
            }
            Expression::Construct(Construct::Isset(construct)) => construct
                .values
                .iter()
                .all(|value| return self.effect_free(value)),
            Expression::Construct(Construct::Empty(construct)) => self.effect_free(construct.value),
            Expression::Call(_) => self.tested(expression).is_some(),
            _ => false,
        };
    }

    fn elements_effect_free<'a>(
        &self,
        mut elements: impl Iterator<Item = &'a ArrayElement<'arena>>,
    ) -> bool
    where
        'arena: 'a,
    {
        return elements.all(|element| {
            return match element {
                ArrayElement::KeyValue(pair) => {
                    self.effect_free(pair.key) && self.effect_free(pair.value)
                }
                ArrayElement::Value(value) => self.effect_free(value.value),
                ArrayElement::Variadic(_) => false,
                ArrayElement::Missing(_) => true,
            };
        });
    }

    fn fact(&self, name: &[u8], holder: Holder, facts: &Facts) -> Facts {
        let proven = std::iter::once(name.to_vec()).chain(facts.equivalents(name));
        return proven.fold(Facts::default(), |proven, equivalent| {
            return proven.with(self.seeded(&equivalent, holder, None, None));
        });
    }

    fn seeded(
        &self,
        name: &[u8],
        holder: Holder,
        rows: Option<TUnion>,
        value: Option<Value>,
    ) -> Facts {
        if self.aliased.contains(name) {
            return Facts::default();
        }
        return Facts {
            non_empty: BTreeMap::from([(
                name.to_vec(),
                Fact {
                    holder,
                    rows,
                    value,
                    through: None,
                },
            )]),
            ..Facts::default()
        };
    }

    fn counted(&self, expression: &Expression<'arena>) -> Option<(&'arena [u8], Holder)> {
        if let Some(Test::Count(name, holder)) = self.tested(expression) {
            return Some((name, holder));
        }
        return None;
    }

    fn compared(
        &self,
        lhs: &Expression<'arena>,
        comparison: Comparison,
        rhs: &Expression<'arena>,
        truth: bool,
        facts: &Facts,
    ) -> Facts {
        let equality = matches!(
            comparison,
            Comparison::Equal
                | Comparison::NotEqual
                | Comparison::Identical
                | Comparison::NotIdentical
        );
        let sides = if let (Some(counted), Some(bound)) =
            (self.counted(lhs), integer(rhs, self.artifacts))
        {
            Some((counted, 0, bound))
        } else if let (Some(bound), Some(counted)) =
            (integer(lhs, self.artifacts), self.counted(rhs))
        {
            Some((counted, bound, 0))
        } else if let (true, Some(name), true) = (equality, variable(lhs), empty_array(rhs)) {
            self.holder(lhs)
                .filter(|holder| return *holder == Holder::Array)
                .map(|holder| return ((name, holder), 0, 0))
        } else if let (true, true, Some(name)) = (equality, empty_array(lhs), variable(rhs)) {
            self.holder(rhs)
                .filter(|holder| return *holder == Holder::Array)
                .map(|holder| return ((name, holder), 0, 0))
        } else {
            None
        };
        let Some(((name, holder), left, right)) = sides else {
            return Facts::default();
        };
        if comparison.holds(left, right) == truth {
            return Facts::default();
        }
        return self.fact(name, holder, facts);
    }

    fn term(&self, expression: &Expression<'arena>) -> Option<Term> {
        return match bare(expression) {
            Expression::Literal(Literal::Integer(literal)) => literal
                .value
                .and_then(|value| return i64::try_from(value).ok())
                .map(Term::Integer),
            Expression::Variable(Variable::Direct(direct)) if self.is_int(expression) => {
                Some(Term::Variable(direct.name.to_vec()))
            }
            _ => None,
        };
    }

    fn is_int(&self, expression: &Expression<'arena>) -> bool {
        return self
            .artifacts
            .get_expression_type(expression)
            .is_some_and(|union| {
                return !union.types.is_empty()
                    && union.types.iter().all(|atomic| {
                        return matches!(atomic, TAtomic::Scalar(TScalar::Integer(_)));
                    });
            });
    }

    fn numeric(
        &self,
        lhs: &Expression<'arena>,
        comparison: Comparison,
        rhs: &Expression<'arena>,
        truth: bool,
    ) -> Facts {
        let (Some(left), Some(right)) = (self.term(lhs), self.term(rhs)) else {
            return Facts::default();
        };
        let comparison = if truth {
            comparison
        } else {
            comparison.negate()
        };
        let mut facts = Facts::default();
        if let Term::Variable(name) = &left
            && let Term::Integer(value) = right
            && let Some(bound) = against(comparison, value, Side::Left)
        {
            facts.integers.insert(name.clone(), bound);
        }
        if let Term::Integer(value) = left
            && let Term::Variable(name) = &right
            && let Some(bound) = against(comparison, value, Side::Right)
        {
            facts.integers.insert(name.clone(), bound);
        }
        match comparison {
            Comparison::Less => {
                facts.relations.insert(Relation {
                    less: left,
                    more: right,
                    strict: true,
                });
            }
            Comparison::AtMost => {
                facts.relations.insert(Relation {
                    less: left,
                    more: right,
                    strict: false,
                });
            }
            Comparison::Greater => {
                facts.relations.insert(Relation {
                    less: right,
                    more: left,
                    strict: true,
                });
            }
            Comparison::AtLeast => {
                facts.relations.insert(Relation {
                    less: right,
                    more: left,
                    strict: false,
                });
            }
            Comparison::Equal | Comparison::Identical => {
                facts.relations.insert(Relation {
                    less: left.clone(),
                    more: right.clone(),
                    strict: false,
                });
                facts.relations.insert(Relation {
                    less: right,
                    more: left,
                    strict: false,
                });
            }
            Comparison::NotEqual | Comparison::NotIdentical => {}
        }
        return facts;
    }

    fn when(&self, condition: &Expression<'arena>, truth: bool, facts: &Facts) -> Facts {
        return match bare(condition) {
            Expression::UnaryPrefix(unary)
                if matches!(unary.operator, UnaryPrefixOperator::Not(_)) =>
            {
                self.when(unary.operand, !truth, facts)
            }
            Expression::Binary(binary) => match (&binary.operator, truth) {
                (BinaryOperator::And(_) | BinaryOperator::LowAnd(_), true)
                | (BinaryOperator::Or(_) | BinaryOperator::LowOr(_), false) => {
                    let lhs = self.when(binary.lhs, truth, facts);
                    return self
                        .after(binary.rhs, facts.clone().with(lhs))
                        .with(self.when(binary.rhs, truth, facts));
                }
                (operator, _) => {
                    Comparison::of(operator).map_or_else(Facts::default, |comparison| {
                        return self
                            .compared(binary.lhs, comparison, binary.rhs, truth, facts)
                            .with(self.numeric(binary.lhs, comparison, binary.rhs, truth));
                    })
                }
            },
            Expression::Variable(Variable::Direct(direct)) if truth => {
                if self.holder(bare(condition)) == Some(Holder::Array) {
                    self.fact(direct.name, Holder::Array, facts)
                } else {
                    Facts::default()
                }
            }
            tested => match (self.tested(tested), truth) {
                (Some(Test::Empty(name, holder)), false)
                | (Some(Test::NotEmpty(name, holder) | Test::Count(name, holder)), true) => {
                    self.fact(name, holder, facts)
                }
                _ => Facts::default(),
            },
        };
    }

    fn typed_non_empty(&self, expression: &Expression<'arena>) -> bool {
        let touched = touched_by_expression(expression);
        return !touched.everything
            && touched.variables.is_disjoint(&self.aliased)
            && self
                .artifacts
                .get_expression_type(expression)
                .is_some_and(non_empty);
    }

    fn non_empty(&self, expression: &Expression<'arena>, facts: &Facts) -> bool {
        if self.typed_non_empty(expression) || self.valued(expression, facts).is_some() {
            return true;
        }
        if matches!(
            expression,
            Expression::Call(Call::Method(_) | Call::StaticMethod(_))
        ) && self.invoked_all(expression)
        {
            return true;
        }
        return match expression {
            Expression::Parenthesized(inner) => self.non_empty(inner.expression, facts),
            Expression::Array(array) => has_element(array.elements.iter()),
            Expression::LegacyArray(array) => has_element(array.elements.iter()),
            Expression::Variable(Variable::Direct(direct)) => {
                facts.non_empty.contains_key(direct.name)
            }
            Expression::Conditional(conditional) => {
                let entered = self.after(conditional.condition, facts.clone());
                let guarding = guarding(conditional.condition, facts);
                let otherwise = self.non_empty(
                    conditional.r#else,
                    &entered
                        .clone()
                        .with(self.when(conditional.condition, false, &guarding)),
                );
                otherwise
                    && conditional.then.map_or_else(
                        || return self.holder(conditional.condition) == Some(Holder::Array),
                        |then| {
                            let guarded = self.when(conditional.condition, true, &guarding);
                            return self.non_empty(then, &entered.with(guarded));
                        },
                    )
            }
            Expression::Match(selection) => {
                let mut running = self.after(selection.expression, facts.clone());
                selection.arms.iter().all(|arm| {
                    if let MatchArm::Expression(arm) = arm {
                        for condition in &arm.conditions {
                            running = self.after(condition, running.clone());
                        }
                    }
                    return self.non_empty(arm.expression(), &running);
                })
            }
            Expression::Call(Call::Function(call)) => self.function_result(call, facts),
            Expression::Call(Call::Method(call)) if self.queried(call, facts) => true,
            Expression::Call(Call::Method(call)) => {
                self.keeps(call, facts)
                    && self.holder(call.object) == Some(Holder::Collection)
                    && call
                        .argument_list
                        .arguments
                        .iter()
                        .all(|argument| return self.effect_free(argument_value(argument)))
                    && self.non_empty(call.object, facts)
            }
            _ => false,
        };
    }

    fn function_result(&self, call: &FunctionCall<'arena>, facts: &Facts) -> bool {
        let (Some(name), Some(arguments)) = (self.called(call), positional(&call.argument_list))
        else {
            return false;
        };
        return match (name.as_slice(), arguments.as_slice()) {
            (b"array_values" | b"array_keys", [array]) => self.non_empty(array, facts),
            (b"array_map", [callback, array]) => {
                self.non_empty(array, &self.after(callback, facts.clone()))
            }
            (b"array_chunk", [source, size] | [source, size, _]) => {
                return integer(size, self.artifacts).is_some_and(|size| return 0 < size)
                    && self.non_empty(source, facts);
            }
            (b"array_slice", [source, offset, length]) => {
                let (Some(offset), Some(length)) = (
                    integer(offset, self.artifacts),
                    integer(length, self.artifacts),
                ) else {
                    return false;
                };
                let Some(source_type) = self.artifacts.get_expression_type(source) else {
                    return false;
                };
                return super::slice_non_empty(source_type, offset, length);
            }
            _ => false,
        };
    }
}
