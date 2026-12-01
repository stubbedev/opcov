use std::collections::{BTreeMap, BTreeSet};

use mago_allocator::LocalArena;
use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::build_synthetic_name;
use mago_codex::metadata::CodebaseMetadata;
use mago_database::file::HasFileId;
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Argument, ArgumentList, ArrayElement, ArrowFunction, Assignment, Call, ClassLikeMemberSelector,
    Closure, ClosureUseClauseVariable, DirectVariable, Expression, Foreach, ForeachTarget,
    Function, Global, IndirectVariable, Instantiation, LiteralString, Method, MethodCall,
    MethodPartialApplication, NestedVariable, NullSafeMethodCall, Program, Static, StaticItem,
    StaticMethodCall, StaticMethodPartialApplication, TryCatchClause, UnaryPostfix, UnaryPrefix,
    UnaryPrefixOperator, Unset, Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;
use mago_word::empty_word;
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

use super::flow::DYNAMIC_SCOPE;
use crate::analysis::{Context, with_analysis};
use crate::binding::Closed;
use crate::consumers::Mentions;
use crate::hierarchy::Hierarchy;
use crate::index::Source;
use crate::inferred::{ByReference, Parameter as Referenced};
use crate::syntax::{Slot, argument_value};
use crate::types::{Classes, Reading, classes_of};

const MACRO: &[u8] = b"macro";
const CLOSURE: &str = "closure";
const CONSTRUCTOR: &str = "__construct";

pub(crate) type Spans = BTreeMap<(u32, u32), Vec<String>>;

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Supplied(BTreeMap<String, Spans>);

impl Supplied {
    pub(crate) fn of(&self, path: &str) -> Option<&Spans> {
        return self.0.get(path);
    }

    pub(crate) fn differing<'s>(&'s self, other: &'s Self) -> impl Iterator<Item = &'s str> {
        return self
            .0
            .keys()
            .chain(other.0.keys())
            .filter(|path| return self.0.get(*path) != other.0.get(*path))
            .map(String::as_str);
    }
}

struct Untyped<'s> {
    source: &'s Source,
    closure: Closed,
    name: String,
    parameters: Vec<(usize, Vec<u8>)>,
}

#[derive(Default)]
struct Observed {
    unseen: bool,
    supplied: BTreeMap<usize, Vec<Option<Vec<String>>>>,
}

impl Observed {
    fn merge(&mut self, other: Self) {
        self.unseen |= other.unseen;
        for (position, supplied) in other.supplied {
            self.supplied.entry(position).or_default().extend(supplied);
        }
    }

    fn classes(&self, position: usize) -> Option<Vec<String>> {
        if self.unseen {
            return None;
        }
        let mut classes: Vec<String> = Vec::new();
        for supplied in self.supplied.get(&position)? {
            classes.extend(supplied.as_ref()?.iter().cloned());
        }
        classes.sort();
        classes.dedup();
        return Some(classes);
    }
}

type Wanted = BTreeMap<String, BTreeSet<usize>>;

struct Calls<'r> {
    artifacts: Option<&'r AnalysisArtifacts>,
    observed: BTreeMap<String, Observed>,
    registering: BTreeSet<u32>,
}

struct CallReader<'r> {
    wanted: &'r Wanted,
}

fn lowercase(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).to_ascii_lowercase();
}

const fn selected<'s>(selector: &ClassLikeMemberSelector<'s>) -> Option<&'s [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn positional<'a, 'arena>(
    arguments: &'a ArgumentList<'arena>,
    position: usize,
) -> Option<&'a Expression<'arena>> {
    for (index, argument) in arguments.arguments.iter().enumerate() {
        let Argument::Positional(positional) = argument else {
            return None;
        };
        if positional.ellipsis.is_some() {
            return None;
        }
        if index == position {
            return Some(positional.value);
        }
    }
    return None;
}

fn objects(artifacts: Option<&AnalysisArtifacts>, value: &Expression<'_>) -> Option<Vec<String>> {
    let classes = classes_of(
        artifacts?.get_expression_type(value)?,
        None,
        Reading::Objects,
    );
    return (!classes.is_open()).then(|| return classes.known().to_vec());
}

impl CallReader<'_> {
    fn unseen(&self, name: &[u8], calls: &mut Calls<'_>) {
        if let Some((name, _)) = self.wanted.get_key_value(&lowercase(name)) {
            calls.observed.entry(name.clone()).or_default().unseen = true;
        }
    }

    fn called(
        &self,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        calls: &mut Calls<'_>,
    ) {
        let Some(method) = selected(selector) else {
            return;
        };
        if method.eq_ignore_ascii_case(MACRO) {
            if let Some(name) = positional(arguments, 0) {
                calls.registering.insert(name.span().start.offset);
            }
            return;
        }
        let Some((name, positions)) = self.wanted.get_key_value(&lowercase(method)) else {
            return;
        };
        let artifacts = calls.artifacts;
        let observed = calls.observed.entry(name.clone()).or_default();
        for position in positions {
            let supplied =
                positional(arguments, *position).and_then(|value| return objects(artifacts, value));
            observed
                .supplied
                .entry(*position)
                .or_default()
                .push(supplied);
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Calls<'_>> for CallReader<'_> {
    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, calls: &mut Calls<'_>) {
        self.called(&call.method, &call.argument_list, calls);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        calls: &mut Calls<'_>,
    ) {
        self.called(&call.method, &call.argument_list, calls);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        calls: &mut Calls<'_>,
    ) {
        self.called(&call.method, &call.argument_list, calls);
    }

    fn walk_in_method_partial_application(
        &self,
        partial: &'ast MethodPartialApplication<'arena>,
        calls: &mut Calls<'_>,
    ) {
        if let Some(name) = selected(&partial.method) {
            self.unseen(name, calls);
        }
    }

    fn walk_in_static_method_partial_application(
        &self,
        partial: &'ast StaticMethodPartialApplication<'arena>,
        calls: &mut Calls<'_>,
    ) {
        if let Some(name) = selected(&partial.method) {
            self.unseen(name, calls);
        }
    }

    fn walk_in_literal_string(&self, literal: &'ast LiteralString<'arena>, calls: &mut Calls<'_>) {
        if calls.registering.contains(&literal.span.start.offset) {
            return;
        }
        if let Some(value) = literal.value {
            self.unseen(value, calls);
        }
    }
}

struct Parameter {
    closure: Closed,
    variable: Vec<u8>,
    classes: Vec<String>,
}

type Local = (Closed, Vec<u8>);

#[derive(Default)]
struct Reads {
    frames: Vec<Option<Closed>>,
    found: BTreeMap<Local, Vec<(u32, u32)>>,
    written: BTreeSet<Local>,
    dynamic: BTreeSet<Closed>,
}

impl Reads {
    fn enter(&mut self, span: Span, parameters: &[Parameter]) {
        let closed = Closed::of(span);
        let tracked = parameters
            .iter()
            .any(|parameter| return parameter.closure == closed);
        self.frames.push(tracked.then_some(closed));
    }

    fn enclosing(&self) -> impl Iterator<Item = Closed> {
        return self.frames.iter().flatten().copied();
    }

    fn write(&mut self, variable: &[u8]) {
        let written: Vec<Local> = self
            .enclosing()
            .map(|closed| return (closed, variable.to_vec()))
            .collect();
        self.written.extend(written);
    }

    fn poison(&mut self) {
        let dynamic: Vec<Closed> = self.enclosing().collect();
        self.dynamic.extend(dynamic);
    }
}

struct ReadReader<'r, 'arena> {
    names: &'r ResolvedNames<'arena>,
    by_reference: &'r ByReference,
    parameters: &'r [Parameter],
}

impl ReadReader<'_, '_> {
    fn mark(&self, expression: &Expression<'_>, reads: &mut Reads) {
        match expression {
            Expression::Variable(Variable::Direct(variable)) => reads.write(variable.name),
            Expression::Variable(_) => reads.poison(),
            Expression::UnaryPrefix(unary)
                if matches!(unary.operator, UnaryPrefixOperator::Reference(_)) =>
            {
                self.mark(unary.operand, reads);
            }
            Expression::Array(array) => self.elements(array.elements.iter(), reads),
            Expression::LegacyArray(array) => self.elements(array.elements.iter(), reads),
            Expression::List(list) => self.elements(list.elements.iter(), reads),
            Expression::Parenthesized(inner) => self.mark(inner.expression, reads),
            _ => {}
        }
    }

    fn elements<'a, 'arena: 'a>(
        &self,
        elements: impl Iterator<Item = &'a ArrayElement<'arena>>,
        reads: &mut Reads,
    ) {
        for element in elements {
            match element {
                ArrayElement::KeyValue(pair) => self.mark(pair.value, reads),
                ArrayElement::Value(value) => self.mark(value.value, reads),
                ArrayElement::Variadic(variadic) => self.mark(variadic.value, reads),
                ArrayElement::Missing(_) => {}
            }
        }
    }

    fn arguments(
        &self,
        arguments: &ArgumentList<'_>,
        parameters: Option<&Vec<Referenced>>,
        unknown_callee: bool,
        reads: &mut Reads,
    ) {
        for (position, argument) in arguments.arguments.iter().enumerate() {
            if unknown_callee || ByReference::writes(parameters, &Slot::of(position, argument)) {
                self.mark(argument_value(argument), reads);
            }
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Reads> for ReadReader<'_, 'arena> {
    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, reads: &mut Reads) {
        reads.enter(closure.span(), self.parameters);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, reads: &mut Reads) {
        reads.frames.pop();
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, reads: &mut Reads) {
        reads.enter(arrow.span(), self.parameters);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, reads: &mut Reads) {
        reads.frames.pop();
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, reads: &mut Reads) {
        reads.frames.push(None);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, reads: &mut Reads) {
        reads.frames.pop();
    }

    fn walk_in_method(&self, _: &'ast Method<'arena>, reads: &mut Reads) {
        reads.frames.push(None);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, reads: &mut Reads) {
        reads.frames.pop();
    }

    fn walk_in_direct_variable(&self, variable: &'ast DirectVariable<'arena>, reads: &mut Reads) {
        let Some(Some(closed)) = reads.frames.last().copied() else {
            return;
        };
        let span = variable.span();
        reads
            .found
            .entry((closed, variable.name.to_vec()))
            .or_default()
            .push((span.start.offset, span.end.offset));
    }

    fn walk_in_indirect_variable(&self, _: &'ast IndirectVariable<'arena>, reads: &mut Reads) {
        reads.poison();
    }

    fn walk_in_nested_variable(&self, _: &'ast NestedVariable<'arena>, reads: &mut Reads) {
        reads.poison();
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, reads: &mut Reads) {
        self.mark(assignment.lhs, reads);
    }

    fn walk_in_unary_prefix(&self, unary: &'ast UnaryPrefix<'arena>, reads: &mut Reads) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::Reference(_)
                | UnaryPrefixOperator::PreIncrement(_)
                | UnaryPrefixOperator::PreDecrement(_)
        ) {
            self.mark(unary.operand, reads);
        }
    }

    fn walk_in_unary_postfix(&self, unary: &'ast UnaryPostfix<'arena>, reads: &mut Reads) {
        self.mark(unary.operand, reads);
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, reads: &mut Reads) {
        match &foreach.target {
            ForeachTarget::Value(target) => self.mark(target.value, reads),
            ForeachTarget::KeyValue(target) => {
                self.mark(target.key, reads);
                self.mark(target.value, reads);
            }
        }
    }

    fn walk_in_try_catch_clause(&self, clause: &'ast TryCatchClause<'arena>, reads: &mut Reads) {
        if let Some(variable) = &clause.variable {
            reads.write(variable.name);
        }
    }

    fn walk_in_global(&self, global: &'ast Global<'arena>, reads: &mut Reads) {
        for variable in &global.variables {
            match variable {
                Variable::Direct(direct) => reads.write(direct.name),
                Variable::Indirect(_) | Variable::Nested(_) => reads.poison(),
            }
        }
    }

    fn walk_in_static(&self, statics: &'ast Static<'arena>, reads: &mut Reads) {
        for item in &statics.items {
            let variable = match item {
                StaticItem::Abstract(item) => &item.variable,
                StaticItem::Concrete(item) => &item.variable,
            };
            reads.write(variable.name);
        }
    }

    fn walk_in_unset(&self, unset: &'ast Unset<'arena>, reads: &mut Reads) {
        for value in &unset.values {
            self.mark(value, reads);
        }
    }

    fn walk_in_closure_use_clause_variable(
        &self,
        variable: &'ast ClosureUseClauseVariable<'arena>,
        reads: &mut Reads,
    ) {
        if variable.ampersand.is_some() {
            reads.write(variable.variable.name);
        }
    }

    fn walk_in_call(&self, call: &'ast Call<'arena>, reads: &mut Reads) {
        match call {
            Call::Function(function) => {
                let Expression::Identifier(identifier) = function.function else {
                    self.arguments(&function.argument_list, None, true, reads);
                    return;
                };
                let resolved = String::from_utf8_lossy(self.names.get(identifier)).into_owned();
                let local = String::from_utf8_lossy(identifier.value()).into_owned();
                let short = local.rsplit('\\').next().unwrap_or(&local);
                if DYNAMIC_SCOPE
                    .iter()
                    .any(|dynamic| return short.as_bytes().eq_ignore_ascii_case(dynamic))
                {
                    reads.poison();
                }
                let parameters = self.by_reference.function(&resolved, &local);
                self.arguments(&function.argument_list, parameters, false, reads);
            }
            Call::Method(method) => {
                let (parameters, unknown) = self.by_reference.selected(&method.method);
                self.arguments(&method.argument_list, parameters, unknown, reads);
            }
            Call::NullSafeMethod(method) => {
                let (parameters, unknown) = self.by_reference.selected(&method.method);
                self.arguments(&method.argument_list, parameters, unknown, reads);
            }
            Call::StaticMethod(method) => {
                let (parameters, unknown) = self.by_reference.selected(&method.method);
                self.arguments(&method.argument_list, parameters, unknown, reads);
            }
        }
    }

    fn walk_in_instantiation(&self, new: &'ast Instantiation<'arena>, reads: &mut Reads) {
        if let Some(arguments) = &new.argument_list {
            let parameters = self.by_reference.method(CONSTRUCTOR);
            self.arguments(arguments, parameters, false, reads);
        }
    }
}

fn untyped<'s>(metadata: &CodebaseMetadata, sources: &'s [Source]) -> Vec<Untyped<'s>> {
    return sources
        .iter()
        .flat_map(|source| {
            let file = &source.file;
            return source
                .record
                .hooks
                .registrations()
                .macro_closures()
                .filter_map(move |(name, closure)| {
                    let function = (
                        empty_word(),
                        build_synthetic_name(CLOSURE, file, closure.span(file.file_id())),
                    );
                    let parameters: Vec<(usize, Vec<u8>)> = metadata
                        .function_likes
                        .get(&function)?
                        .parameters
                        .iter()
                        .enumerate()
                        .filter(|(_, parameter)| {
                            return parameter.get_type_metadata().is_none()
                                && !parameter.flags.is_by_reference()
                                && !parameter.flags.is_variadic();
                        })
                        .map(|(position, parameter)| {
                            return (position, parameter.get_name().0.as_bytes().to_vec());
                        })
                        .collect();
                    return (!parameters.is_empty()).then(|| {
                        return Untyped {
                            source,
                            closure,
                            name: name.to_ascii_lowercase(),
                            parameters,
                        };
                    });
                });
        })
        .collect();
}

fn observed(
    context: &Context<'_>,
    sources: &[Source],
    wanted: &Wanted,
) -> BTreeMap<String, Observed> {
    let names: BTreeSet<String> = wanted.keys().cloned().collect();
    let mentions = Mentions::new(&names).ok();
    let read: Vec<BTreeMap<String, Observed>> = sources
        .par_iter()
        .filter(|source| {
            return mentions.as_ref().is_none_or(|mentions| {
                return mentions.in_source(source.file.contents.as_ref());
            });
        })
        .map(|source| {
            return with_analysis(
                context,
                &source.file,
                |program: &Program<'_>, _, analysed| {
                    let mut calls = Calls {
                        artifacts: analysed.ok(),
                        observed: BTreeMap::new(),
                        registering: BTreeSet::new(),
                    };
                    CallReader { wanted }.walk_program(program, &mut calls);
                    return calls.observed;
                },
            );
        })
        .collect();
    let mut merged: BTreeMap<String, Observed> = BTreeMap::new();
    for observed in read {
        for (name, observed) in observed {
            merged.entry(name).or_default().merge(observed);
        }
    }
    return merged;
}

fn read_spans(source: &Source, by_reference: &ByReference, parameters: &[Parameter]) -> Spans {
    let arena = LocalArena::new();
    let program = parse_file(&arena, &source.file);
    let names = NameResolver::new(&arena).resolve(program);
    let mut reads = Reads::default();
    ReadReader {
        names: &names,
        by_reference,
        parameters,
    }
    .walk_program(program, &mut reads);
    let mut spans = Spans::new();
    for parameter in parameters {
        let key = (parameter.closure, parameter.variable.clone());
        if reads.dynamic.contains(&parameter.closure) || reads.written.contains(&key) {
            continue;
        }
        for span in reads.found.get(&key).into_iter().flatten() {
            spans.insert(*span, parameter.classes.clone());
        }
    }
    return spans;
}

impl Supplied {
    pub(crate) fn collect(context: &Context<'_>, sources: &[Source]) -> Self {
        let closures = untyped(context.metadata, sources);
        if closures.is_empty() {
            return Self::default();
        }
        let mut wanted = Wanted::new();
        for closure in &closures {
            wanted.entry(closure.name.clone()).or_default().extend(
                closure
                    .parameters
                    .iter()
                    .map(|(position, _)| return *position),
            );
        }
        let observed = observed(context, sources, &wanted);
        let mut by_source: BTreeMap<&str, (&Source, Vec<Parameter>)> = BTreeMap::new();
        for closure in &closures {
            let Some(observed) = observed.get(&closure.name) else {
                continue;
            };
            for (position, variable) in &closure.parameters {
                let Some(classes) = observed.classes(*position) else {
                    continue;
                };
                by_source
                    .entry(closure.source.path.as_str())
                    .or_insert_with(|| return (closure.source, Vec::new()))
                    .1
                    .push(Parameter {
                        closure: closure.closure,
                        variable: variable.clone(),
                        classes,
                    });
            }
        }
        if by_source.is_empty() {
            return Self::default();
        }
        let by_reference = ByReference::of(context.metadata);
        return Self(
            by_source
                .into_iter()
                .map(|(path, (source, parameters))| {
                    return (
                        path.to_owned(),
                        read_spans(source, &by_reference, &parameters),
                    );
                })
                .filter(|(_, spans)| return !spans.is_empty())
                .collect(),
        );
    }
}

pub(crate) fn within(hierarchy: Hierarchy<'_>, classes: &Classes, supplied: &[String]) -> Classes {
    let Classes::Known(known) = classes else {
        return Classes::Known(supplied.to_vec());
    };
    let interface = |class: &str| {
        return hierarchy
            .codebase()
            .get_class_like(class.as_bytes())
            .is_none_or(|metadata| return metadata.kind.is_interface());
    };
    let mut narrowed: Vec<String> = Vec::new();
    for held in known {
        for given in supplied {
            if hierarchy.is(given, held) {
                narrowed.push(given.clone());
            } else if hierarchy.is(held, given) {
                narrowed.push(held.clone());
            } else if interface(held) || interface(given) {
                narrowed.push(held.clone());
                narrowed.push(given.clone());
            }
        }
    }
    narrowed.sort();
    narrowed.dedup();
    return Classes::Known(narrowed);
}
