use std::collections::{BTreeMap, BTreeSet};
use std::slice;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::union::TUnion;
use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, Assignment, Call,
    ClassLikeMemberSelector, Closure, ClosureUseClauseVariable, Construct, EvalConstruct,
    Expression, Function, FunctionCall, FunctionLikeParameter, Global, IfBody, IncludeConstruct,
    IncludeOnceConstruct, IndirectVariable, Label, Literal, MatchArm, Method, MethodBody,
    NestedVariable, RequireConstruct, RequireOnceConstruct, Return, Statement, StaticAbstractItem,
    StaticConcreteItem, UnaryPrefix, UnaryPrefixOperator, Variable,
};
use mago_syntax::cst::{BinaryOperator, DirectVariable, If};
use mago_syntax::walker::Walker;

use super::{Comparison, bare, is_reference, non_empty, variable};
use crate::syntax::argument_value;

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
const OVERWRITING: [&[u8]; 2] = [b"extract", b"parse_str"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Holder {
    Array,
    Collection,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
struct Facts(BTreeMap<Vec<u8>, Holder>);

impl Facts {
    fn with(mut self, other: Self) -> Self {
        self.0.extend(other.0);
        return self;
    }

    fn meet(mut self, other: &Self) -> Self {
        self.0
            .retain(|name, holder| return other.0.get(name) == Some(holder));
        return self;
    }

    fn disturbed(mut self, touched: &Touched, effectful: bool) -> Self {
        if touched.everything {
            return Self::default();
        }
        self.0.retain(|name, holder| {
            return !(touched.variables.contains(name)
                || effectful && *holder == Holder::Collection);
        });
        return self;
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

fn touched_by_expression(expression: &Expression<'_>) -> Touched {
    let mut touched = Touched::default();
    Toucher.walk_expression(expression, &mut touched);
    return touched;
}

fn touched_by_statement(statement: &Statement<'_>) -> Touched {
    let mut touched = Touched::default();
    Toucher.walk_statement(statement, &mut touched);
    return touched;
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

fn positional<'e, 'arena>(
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

fn integer(expression: &Expression<'_>) -> Option<i64> {
    return match bare(expression) {
        Expression::Literal(Literal::Integer(literal)) => literal
            .value
            .and_then(|value| return i64::try_from(value).ok()),
        _ => None,
    };
}

fn empty_array(expression: &Expression<'_>) -> bool {
    return match bare(expression) {
        Expression::Array(array) => array.elements.is_empty(),
        Expression::LegacyArray(array) => array.elements.is_empty(),
        _ => false,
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

const fn member<'a>(selector: &ClassLikeMemberSelector<'a>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        _ => None,
    };
}

fn one_of(name: &[u8], names: &[&[u8]]) -> bool {
    return names
        .iter()
        .any(|wanted| return name.eq_ignore_ascii_case(wanted));
}

pub(super) struct Prover<'p, 'arena> {
    pub(super) metadata: &'p CodebaseMetadata,
    pub(super) names: &'p ResolvedNames<'arena>,
    pub(super) artifacts: &'p AnalysisArtifacts,
    aliased: BTreeSet<Vec<u8>>,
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
            Statement::Goto(_) => Ok(Flow {
                reachable: false,
                facts,
            }),
            _ => {
                let touched = touched_by_statement(statement);
                let facts = if touched.labels {
                    Facts::default()
                } else {
                    facts.disturbed(&touched, true)
                };
                for returned in returns_in(statement) {
                    self.returned(returned, &facts)?;
                }
                Ok(Flow {
                    reachable: reachable || touched.labels,
                    facts,
                })
            }
        };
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
            let facts = self.after(condition, rest.facts);
            exits.push(self.statements(
                body,
                Flow {
                    reachable: rest.reachable,
                    facts: facts.clone().with(self.when(condition, true)),
                },
            )?);
            rest = Flow {
                reachable: rest.reachable,
                facts: facts.with(self.when(condition, false)),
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
            &touched_by_expression(expression),
            !self.effect_free(expression),
        );
    }

    fn assigned(&self, expression: &Expression<'arena>, facts: Facts) -> Facts {
        let Expression::Assignment(assignment) = bare(expression) else {
            return self.after(expression, facts);
        };
        let proven = assignment.operator.is_assign() && self.non_empty(assignment.rhs, &facts);
        let after = self.after(expression, facts);
        let (true, Some(name), Some(holder)) = (
            proven,
            variable(assignment.lhs),
            self.holder(assignment.rhs),
        ) else {
            return after;
        };
        return after.with(self.fact(name, holder));
    }

    fn holder(&self, expression: &Expression<'arena>) -> Option<Holder> {
        let union = self.artifacts.get_expression_type(expression)?;
        if union.types.is_empty() {
            return None;
        }
        if union
            .types
            .iter()
            .all(|atomic| return matches!(atomic, TAtomic::Array(_)))
        {
            return Some(Holder::Array);
        }
        return self.trusted(union).then_some(Holder::Collection);
    }

    fn trusted(&self, union: &TUnion) -> bool {
        return union.types.iter().all(|atomic| {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                return false;
            };
            let class = named.name.as_bytes();
            return self.metadata.is_instance_of(class, COLLECTION)
                && PRIMITIVES.iter().all(|method| {
                    return self
                        .metadata
                        .get_declaring_method_class(class, method)
                        .is_some_and(|declaring| {
                            return one_of(declaring.as_bytes(), &TRUSTED);
                        });
                });
        });
    }

    fn called(&self, call: &FunctionCall<'arena>) -> Option<Vec<u8>> {
        let Expression::Identifier(identifier) = call.function else {
            return None;
        };
        return [self.names.get(identifier), identifier.value()]
            .into_iter()
            .find(|candidate| return self.metadata.get_function(candidate).is_some())
            .map(<[u8]>::to_ascii_lowercase);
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

    fn fact(&self, name: &[u8], holder: Holder) -> Facts {
        if self.aliased.contains(name) {
            return Facts::default();
        }
        return Facts(BTreeMap::from([(name.to_vec(), holder)]));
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
    ) -> Facts {
        let equality = matches!(
            comparison,
            Comparison::Equal
                | Comparison::NotEqual
                | Comparison::Identical
                | Comparison::NotIdentical
        );
        let sides = if let (Some(counted), Some(bound)) = (self.counted(lhs), integer(rhs)) {
            Some((counted, 0, bound))
        } else if let (Some(bound), Some(counted)) = (integer(lhs), self.counted(rhs)) {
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
        return self.fact(name, holder);
    }

    fn when(&self, condition: &Expression<'arena>, truth: bool) -> Facts {
        return match bare(condition) {
            Expression::UnaryPrefix(unary)
                if matches!(unary.operator, UnaryPrefixOperator::Not(_)) =>
            {
                self.when(unary.operand, !truth)
            }
            Expression::Binary(binary) => match (&binary.operator, truth) {
                (BinaryOperator::And(_) | BinaryOperator::LowAnd(_), true)
                | (BinaryOperator::Or(_) | BinaryOperator::LowOr(_), false) => self
                    .after(binary.rhs, self.when(binary.lhs, truth))
                    .with(self.when(binary.rhs, truth)),
                (operator, _) => {
                    Comparison::of(operator).map_or_else(Facts::default, |comparison| {
                        return self.compared(binary.lhs, comparison, binary.rhs, truth);
                    })
                }
            },
            Expression::Variable(Variable::Direct(direct)) if truth => {
                if self.holder(bare(condition)) == Some(Holder::Array) {
                    self.fact(direct.name, Holder::Array)
                } else {
                    Facts::default()
                }
            }
            tested => match (self.tested(tested), truth) {
                (Some(Test::Empty(name, holder)), false)
                | (Some(Test::NotEmpty(name, holder) | Test::Count(name, holder)), true) => {
                    self.fact(name, holder)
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
        if self.typed_non_empty(expression) {
            return true;
        }
        return match expression {
            Expression::Parenthesized(inner) => self.non_empty(inner.expression, facts),
            Expression::Array(array) => has_element(array.elements.iter()),
            Expression::LegacyArray(array) => has_element(array.elements.iter()),
            Expression::Variable(Variable::Direct(direct)) => facts.0.contains_key(direct.name),
            Expression::Conditional(conditional) => {
                let entered = self.after(conditional.condition, facts.clone());
                let otherwise = self.non_empty(
                    conditional.r#else,
                    &entered
                        .clone()
                        .with(self.when(conditional.condition, false)),
                );
                otherwise
                    && conditional.then.map_or_else(
                        || return self.holder(conditional.condition) == Some(Holder::Array),
                        |then| {
                            return self.non_empty(
                                then,
                                &entered.with(self.when(conditional.condition, true)),
                            );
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
            Expression::Call(Call::Method(call)) => {
                member(&call.method).is_some_and(|method| return one_of(method, &PRESERVING))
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
            _ => false,
        };
    }
}
