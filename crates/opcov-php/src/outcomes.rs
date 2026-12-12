use std::collections::{BTreeMap, BTreeSet};
use std::fmt;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::union::TUnion;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, Assignment, AssignmentOperator, Binary, BinaryOperator, Block, ClassLikeMemberSelector,
    Conditional, Expression, If, IfColonDelimitedBodyElseIfClause, IfStatementBodyElseIfClause,
    Match, MatchArm, NullSafeMethodCall, NullSafePropertyAccess, Program, Statement, Static,
    Variable,
};
use mago_syntax::walker::Walker;
use mago_word::{Word, ascii_lowercase_word};
use serde::{Deserialize, Serialize};

use crate::analysis::with_analysis;
use crate::index::Index;
use crate::iteration::{IterationError, Iterations, TypedLoop};
use crate::lookups::Lookups;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Test {
    If,
    Ternary,
    ShortTernary,
    And,
    Or,
    Coalesce,
    Nullsafe,
}

impl Test {
    const fn name(self) -> &'static str {
        return match self {
            Self::If => "if condition",
            Self::Ternary => "ternary",
            Self::ShortTernary => "short ternary",
            Self::And => "`&&`",
            Self::Or => "`||`",
            Self::Coalesce => "`??`",
            Self::Nullsafe => "null-safe access",
        };
    }

    fn always(self, operand: &TUnion, may_be_unset: bool) -> Option<Always> {
        if operand.is_never() {
            return None;
        }
        return match self {
            Self::If | Self::Ternary | Self::ShortTernary | Self::And | Self::Or => {
                if operand.is_always_truthy() {
                    Some(Always::Truthy)
                } else if operand.is_always_falsy() {
                    Some(Always::Falsy)
                } else {
                    None
                }
            }
            Self::Coalesce | Self::Nullsafe => {
                if may_be_unset {
                    None
                } else if operand.is_null() {
                    Some(Always::Null)
                } else if operand.has_nullish()
                    || operand.possibly_undefined()
                    || operand.possibly_undefined_from_try()
                {
                    None
                } else {
                    Some(Always::NonNull)
                }
            }
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub struct Branch {
    pub start: u32,
    pub end: u32,
    pub test: Test,
}

impl Branch {
    const fn of(span: mago_span::Span, test: Test) -> Self {
        return Self {
            start: span.start.offset,
            end: span.end.offset,
            test,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Always {
    Truthy,
    Falsy,
    NonNull,
    Null,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Decided {
    pub branch: Branch,
    pub always: Always,
    pub r#type: String,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Sites {
    pub loops: BTreeSet<u32>,
    pub matches: BTreeSet<u32>,
    pub branches: BTreeSet<Branch>,
    pub ends: BTreeSet<u32>,
}

impl Sites {
    #[must_use]
    pub const fn is_empty(&self) -> bool {
        return self.loops.is_empty()
            && self.matches.is_empty()
            && self.branches.is_empty()
            && self.ends.is_empty();
    }

    const fn typed(&self) -> bool {
        return !(self.matches.is_empty() && self.branches.is_empty() && self.ends.is_empty());
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Impossible {
    pub offset: u32,
    pub r#type: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case", tag = "file")]
pub enum Outcomes {
    NotIndexed,
    Analysed {
        loops: Vec<TypedLoop>,
        matches: Vec<Impossible>,
        branches: Vec<Decided>,
        ends: Vec<Impossible>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum OutcomeError {
    Loops(IterationError),
    Analysis { path: String, error: String },
    NoMatch { path: String, offset: u32 },
    NoBranch { path: String, branch: Branch },
}

impl fmt::Display for OutcomeError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Loops(error) => error.fmt(formatter),
            Self::Analysis { path, error } => write!(
                formatter,
                "cannot type the outcomes of {path}: the analyzer failed: {error}"
            ),
            Self::NoMatch { path, offset } => write!(
                formatter,
                "cannot type the match at byte {offset} of {path}: the indexed copy of the file has no match expression there"
            ),
            Self::NoBranch { path, branch } => write!(
                formatter,
                "cannot type the {} at bytes {}..{} of {path}: the indexed copy of the file has no such expression there",
                branch.test.name(),
                branch.start,
                branch.end
            ),
        };
    }
}

impl std::error::Error for OutcomeError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        return match self {
            Self::Loops(error) => Some(error),
            Self::Analysis { .. } | Self::NoMatch { .. } | Self::NoBranch { .. } => None,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
enum Value {
    Case { enumeration: Word, case: Word },
    Literal(TAtomic),
}

fn enum_cases(name: Word, metadata: &CodebaseMetadata) -> Option<impl Iterator<Item = Value>> {
    let declared = metadata.get_enum(name.as_bytes())?;
    let enumeration = ascii_lowercase_word(name.as_bytes());
    return Some(
        declared
            .enum_cases
            .keys()
            .map(move |&case| return Value::Case { enumeration, case }),
    );
}

fn values(union: &TUnion, metadata: &CodebaseMetadata) -> Option<BTreeSet<Value>> {
    let mut values = BTreeSet::new();
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Scalar(TScalar::Bool(boolean)) if boolean.is_general() => {
                values.insert(Value::Literal(TAtomic::Scalar(TScalar::r#true())));
                values.insert(Value::Literal(TAtomic::Scalar(TScalar::r#false())));
            }
            TAtomic::Object(TObject::Enum(enumeration)) => match enumeration.case {
                Some(case) => {
                    values.insert(Value::Case {
                        enumeration: ascii_lowercase_word(enumeration.name.as_bytes()),
                        case,
                    });
                }
                None => values.extend(enum_cases(enumeration.name, metadata)?),
            },
            _ if atomic.is_literal() => {
                values.insert(Value::Literal(atomic.clone()));
            }
            _ => return None,
        }
    }
    return (!values.is_empty()).then_some(values);
}

fn singleton(union: &TUnion) -> Option<Value> {
    let [atomic] = union.types.as_ref() else {
        return None;
    };
    return match atomic {
        TAtomic::Object(TObject::Enum(enumeration)) => enumeration.case.map(|case| {
            return Value::Case {
                enumeration: ascii_lowercase_word(enumeration.name.as_bytes()),
                case,
            };
        }),
        _ if atomic.is_literal() => Some(Value::Literal(atomic.clone())),
        _ => None,
    };
}

fn exhaustive<'arena>(
    r#match: &Match<'arena>,
    lookups: &Lookups<'_, 'arena>,
    artifacts: &AnalysisArtifacts,
    metadata: &CodebaseMetadata,
) -> Option<String> {
    if lookups.may_miss(r#match.expression) {
        return None;
    }
    let subject = artifacts.get_expression_type(r#match.expression)?;
    let values = values(subject, metadata)?;
    let mut handled = BTreeSet::new();
    for arm in &r#match.arms {
        let MatchArm::Expression(arm) = arm else {
            continue;
        };
        handled.extend(arm.conditions.iter().filter_map(|condition| {
            if lookups.may_miss(condition) {
                return None;
            }
            return artifacts
                .get_expression_type(*condition)
                .and_then(singleton);
        }));
    }
    return values
        .is_subset(&handled)
        .then(|| return subject.get_id().to_string());
}

fn never_ending<'arena>(
    block: &Block<'arena>,
    lookups: &Lookups<'_, 'arena>,
    artifacts: &AnalysisArtifacts,
) -> Option<String> {
    let Some(Statement::Expression(last)) = block.statements.last() else {
        return None;
    };
    if lookups.may_miss(last.expression) {
        return None;
    }
    let ended = artifacts.get_expression_type(last.expression)?;
    return ended.is_never().then(|| return ended.get_id().to_string());
}

struct Unset<'a, 'arena> {
    statics: &'a BTreeSet<&'arena [u8]>,
    artifacts: &'a AnalysisArtifacts,
    metadata: &'a CodebaseMetadata,
}

impl Unset<'_, '_> {
    fn initialized(&self, object: &Expression<'_>, property: &ClassLikeMemberSelector<'_>) -> bool {
        let ClassLikeMemberSelector::Identifier(name) = property else {
            return false;
        };
        let Some(typed) = self.artifacts.get_expression_type(object) else {
            return false;
        };
        let property = [b"$".as_slice(), name.value].concat();
        return typed.types.iter().all(|atomic| {
            let TAtomic::Object(TObject::Named(class)) = atomic else {
                return false;
            };
            return self
                .metadata
                .get_declaring_property(class.name.as_bytes(), &property)
                .is_some_and(|declared| {
                    return declared.flags.has_default() || declared.flags.is_promoted_property();
                });
        });
    }

    fn possible(&self, expression: &Expression<'_>) -> bool {
        return match expression {
            Expression::Parenthesized(inner) => self.possible(inner.expression),
            Expression::Variable(Variable::Direct(variable)) => {
                self.statics.contains(variable.name)
            }
            Expression::ArrayAccess(access) => self.possible(access.array),
            Expression::Access(Access::Property(access)) => {
                !self.initialized(access.object, &access.property)
            }
            Expression::Access(Access::NullSafeProperty(access)) => {
                !self.initialized(access.object, &access.property)
            }
            Expression::Access(Access::StaticProperty(_)) => true,
            _ => false,
        };
    }
}

fn decided<'arena>(
    branch: Branch,
    operand: &Expression<'arena>,
    unset: &Unset<'_, '_>,
    lookups: &Lookups<'_, 'arena>,
) -> Option<Decided> {
    if lookups.may_miss(operand) {
        return None;
    }
    let typed = unset.artifacts.get_expression_type(operand)?;
    return branch
        .test
        .always(typed, unset.possible(operand))
        .map(|always| {
            return Decided {
                branch,
                always,
                r#type: typed.get_id().to_string(),
            };
        });
}

#[derive(Default)]
struct Found<'ast, 'arena> {
    matches: BTreeMap<u32, &'ast Match<'arena>>,
    branches: BTreeMap<Branch, &'ast Expression<'arena>>,
    statics: BTreeSet<&'arena [u8]>,
    ends: BTreeMap<u32, &'ast Block<'arena>>,
}

struct Asked<'s> {
    sites: &'s Sites,
}

impl Asked<'_> {
    fn branch<'ast, 'arena>(
        &self,
        span: mago_span::Span,
        test: Test,
        operand: &'ast Expression<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        let branch = Branch::of(span, test);
        if self.sites.branches.contains(&branch) {
            found.branches.insert(branch, operand);
        }
    }

    fn condition<'ast, 'arena>(
        &self,
        condition: &'ast Expression<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        self.branch(condition.span(), Test::If, condition, found);
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Found<'ast, 'arena>> for Asked<'_> {
    fn walk_in_if(&self, r#if: &'ast If<'arena>, found: &mut Found<'ast, 'arena>) {
        self.condition(r#if.condition, found);
    }

    fn walk_in_if_statement_body_else_if_clause(
        &self,
        clause: &'ast IfStatementBodyElseIfClause<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        self.condition(clause.condition, found);
    }

    fn walk_in_if_colon_delimited_body_else_if_clause(
        &self,
        clause: &'ast IfColonDelimitedBodyElseIfClause<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        self.condition(clause.condition, found);
    }

    fn walk_in_conditional(
        &self,
        conditional: &'ast Conditional<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        let test = if conditional.then.is_some() {
            Test::Ternary
        } else {
            Test::ShortTernary
        };
        self.branch(conditional.span(), test, conditional.condition, found);
    }

    fn walk_in_binary(&self, binary: &'ast Binary<'arena>, found: &mut Found<'ast, 'arena>) {
        let test = match binary.operator {
            BinaryOperator::NullCoalesce(_) => Test::Coalesce,
            BinaryOperator::And(_) | BinaryOperator::LowAnd(_) => Test::And,
            BinaryOperator::Or(_) | BinaryOperator::LowOr(_) => Test::Or,
            _ => return,
        };
        self.branch(binary.span(), test, binary.lhs, found);
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        if matches!(assignment.operator, AssignmentOperator::Coalesce(_)) {
            self.branch(assignment.span(), Test::Coalesce, assignment.lhs, found);
        }
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        self.branch(access.span(), Test::Nullsafe, access.object, found);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        found: &mut Found<'ast, 'arena>,
    ) {
        self.branch(call.span(), Test::Nullsafe, call.object, found);
    }

    fn walk_in_static(&self, r#static: &'ast Static<'arena>, found: &mut Found<'ast, 'arena>) {
        found.statics.extend(
            r#static
                .items
                .iter()
                .map(|item| return item.variable().name),
        );
    }

    fn walk_in_match(&self, r#match: &'ast Match<'arena>, found: &mut Found<'ast, 'arena>) {
        let offset = r#match.span().start.offset;
        if self.sites.matches.contains(&offset) {
            found.matches.insert(offset, r#match);
        }
    }

    fn walk_in_block(&self, block: &'ast Block<'arena>, found: &mut Found<'ast, 'arena>) {
        let offset = block.right_brace.end.offset;
        if self.sites.ends.contains(&offset) {
            found.ends.insert(offset, block);
        }
    }
}

#[derive(Default)]
struct Proven {
    matches: Vec<Impossible>,
    branches: Vec<Decided>,
    ends: Vec<Impossible>,
}

impl Index {
    pub fn outcomes(&self, path: &str, sites: &Sites) -> Result<Outcomes, OutcomeError> {
        let Some(source) = self
            .positions
            .get(path)
            .and_then(|position| return self.sources.get(*position))
        else {
            return Ok(Outcomes::NotIndexed);
        };
        let loops = if sites.loops.is_empty() {
            Vec::new()
        } else {
            match self
                .iterations(path, &sites.loops)
                .map_err(OutcomeError::Loops)?
            {
                Iterations::NotIndexed => return Ok(Outcomes::NotIndexed),
                Iterations::Analysed { loops } => loops,
            }
        };
        let proven = if sites.typed() {
            let project = self.project_files();
            crate::parallel::analysed(|| {
                return with_analysis(&self.context(), &source.file, |program, names, analysed| {
                    let artifacts = analysed.map_err(|error| {
                        return OutcomeError::Analysis {
                            path: path.to_owned(),
                            error: error.to_string(),
                        };
                    })?;
                    let lookups = Lookups::of(
                        program,
                        names,
                        artifacts,
                        &self.metadata,
                        &source.file,
                        &project,
                    );
                    return self.impossible(path, sites, program, artifacts, &lookups);
                });
            })?
        } else {
            Proven::default()
        };
        return Ok(Outcomes::Analysed {
            loops,
            matches: proven.matches,
            branches: proven.branches,
            ends: proven.ends,
        });
    }

    fn impossible<'arena>(
        &self,
        path: &str,
        sites: &Sites,
        program: &Program<'arena>,
        artifacts: &AnalysisArtifacts,
        lookups: &Lookups<'_, 'arena>,
    ) -> Result<Proven, OutcomeError> {
        let mut found = Found::default();
        Asked { sites }.walk_program(program, &mut found);
        if let Some(&offset) = sites
            .matches
            .iter()
            .find(|offset| return !found.matches.contains_key(offset))
        {
            return Err(OutcomeError::NoMatch {
                path: path.to_owned(),
                offset,
            });
        }
        if let Some(&branch) = sites
            .branches
            .iter()
            .find(|branch| return !found.branches.contains_key(branch))
        {
            return Err(OutcomeError::NoBranch {
                path: path.to_owned(),
                branch,
            });
        }
        let unset = Unset {
            statics: &found.statics,
            artifacts,
            metadata: &self.metadata,
        };
        let branches = found
            .branches
            .iter()
            .filter_map(|(&branch, operand)| {
                return decided(branch, operand, &unset, lookups);
            })
            .collect();
        let matches = found
            .matches
            .into_iter()
            .filter_map(|(offset, r#match)| {
                return exhaustive(r#match, lookups, artifacts, &self.metadata)
                    .map(|r#type| return Impossible { offset, r#type });
            })
            .collect();
        let ends = found
            .ends
            .into_iter()
            .filter_map(|(offset, block)| {
                return never_ending(block, lookups, artifacts)
                    .map(|r#type| return Impossible { offset, r#type });
            })
            .collect();
        return Ok(Proven {
            matches,
            branches,
            ends,
        });
    }
}
