use std::collections::{BTreeMap, BTreeSet, HashSet};

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::object::TObject;
use mago_database::file::{File, FileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::node::Node;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayAccess, ArrowFunction, Assignment,
    AssignmentOperator, Class, ClassLikeMemberSelector, Closure, Enum, Expression, Foreach,
    Function, FunctionCall, FunctionLikeParameterList, Global, Identifier, Interface, Method,
    MethodCall, NullSafeMethodCall, Program, PropertyHook, StaticMethodCall, Trait, Variable,
};
use mago_syntax::walker::Walker;

const EXTRACT: &[u8] = b"extract";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
struct Taint {
    depth: Option<u8>,
}

impl Taint {
    const CLEAN: Self = Self { depth: None };
    const VALUE: Self = Self { depth: Some(0) };
    const INSIDE: Self = Self { depth: Some(1) };

    const fn key(self) -> (bool, u8) {
        return match self.depth {
            None => (false, 0),
            Some(depth) => (true, u8::MAX.saturating_sub(depth)),
        };
    }

    fn map(self, change: impl FnOnce(u8) -> u8) -> Self {
        return Self {
            depth: self.depth.map(change),
        };
    }

    fn contained(self) -> Self {
        return self.deeper(1);
    }

    fn deeper(self, levels: u8) -> Self {
        return self.map(|depth| return depth.saturating_add(levels));
    }

    fn read(self) -> Self {
        return self.map(|depth| return depth.saturating_sub(1));
    }

    fn non_null(self) -> Self {
        return self.map(|depth| return depth.max(1));
    }
}

impl PartialOrd for Taint {
    fn partial_cmp(&self, other: &Self) -> Option<std::cmp::Ordering> {
        return Some(self.cmp(other));
    }
}

impl Ord for Taint {
    fn cmp(&self, other: &Self) -> std::cmp::Ordering {
        return self.key().cmp(&other.key());
    }
}

fn declared(
    native: Option<&TypeMetadata>,
    effective: Option<&TypeMetadata>,
    untyped: Taint,
) -> Taint {
    let Some(effective) = effective else {
        return untyped;
    };
    let native = native.map(|native| return &native.type_union);
    let verified = !effective.from_docblock && !effective.inferred;
    if verified
        || native.is_some_and(|native| return native.get_id() == effective.type_union.get_id())
    {
        return Taint::CLEAN;
    }
    if native.is_some_and(|native| return !native.accepts_null())
        || effective.type_union.accepts_null()
    {
        return Taint::INSIDE;
    }
    return Taint::VALUE;
}

fn verified_non_null(native: Option<&TypeMetadata>) -> bool {
    return native.is_some_and(|native| return !native.type_union.accepts_null());
}

fn holds_inputs(callee: &FunctionLikeMetadata, ours: bool) -> bool {
    if verified_non_null(callee.return_type_declaration_metadata.as_ref()) {
        return true;
    }
    if ours {
        return false;
    }
    return callee
        .return_type_metadata
        .as_ref()
        .is_some_and(|returned| {
            let returned = &returned.type_union;
            return !returned.is_mixed() && !returned.has_template();
        });
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Root<'arena> {
    Variable(&'arena [u8]),
    Static,
}

enum Source<'ast, 'arena> {
    Destructured,
    Read(&'ast Expression<'arena>),
    Element(&'ast Expression<'arena>),
}

struct Assigned<'ast, 'arena> {
    roots: Vec<Root<'arena>>,
    levels: u8,
    source: Source<'ast, 'arena>,
}

struct Bound<'ast, 'arena> {
    parameters: Vec<(Root<'arena>, bool)>,
    inputs: Vec<&'ast Expression<'arena>>,
}

struct Scope<'ast, 'arena> {
    span: Span,
    declared: Vec<(Root<'arena>, Taint)>,
    assigned: Vec<Assigned<'ast, 'arena>>,
    bound: Vec<Bound<'ast, 'arena>>,
    everything: bool,
}

struct Collected<'ast, 'arena> {
    open: Vec<usize>,
    scopes: Vec<Scope<'ast, 'arena>>,
    classes: Vec<Option<&'arena [u8]>>,
    owners: Vec<(Span, &'arena [u8])>,
    callbacks: BTreeSet<u32>,
}

impl<'ast, 'arena> Collected<'ast, 'arena> {
    fn enter(&mut self, span: Span) {
        self.open.push(self.scopes.len());
        self.scopes.push(Scope {
            span,
            declared: Vec::new(),
            assigned: Vec::new(),
            bound: Vec::new(),
            everything: false,
        });
    }

    fn leave(&mut self) {
        self.open.pop();
    }

    fn scope(&mut self) -> Option<&mut Scope<'ast, 'arena>> {
        let position = *self.open.last()?;
        return self.scopes.get_mut(position);
    }

    fn assign(&mut self, assigned: Assigned<'ast, 'arena>) {
        if let Some(scope) = self.scope() {
            scope.assigned.push(assigned);
        }
    }

    fn declare(&mut self, root: Root<'arena>, taint: Taint) {
        if let Some(scope) = self.scope() {
            scope.declared.push((root, taint));
        }
    }

    fn bind(&mut self, bound: Bound<'ast, 'arena>) {
        if let Some(scope) = self.scope() {
            scope.bound.push(bound);
        }
    }

    fn overwrite_everything(&mut self) {
        if let Some(scope) = self.scope() {
            scope.everything = true;
        }
    }

    fn enter_class(&mut self, span: Span, name: Option<&'arena [u8]>) {
        self.classes.push(name);
        if let Some(name) = name {
            self.owners.push((span, name));
        }
    }

    fn untyped(&self, closure: Span) -> Taint {
        if self.callbacks.contains(&closure.start.offset) {
            return Taint::CLEAN;
        }
        return Taint::VALUE;
    }

    fn class(&self) -> Option<&'arena [u8]> {
        return self.classes.last().copied().flatten();
    }
}

fn root<'arena>(target: &Expression<'arena>) -> Option<(Root<'arena>, u8)> {
    let inner = |inside: &Expression<'arena>| {
        return root(inside).map(|(found, levels)| return (found, levels.saturating_add(1)));
    };
    return match target.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => {
            Some((Root::Variable(variable.name), 0))
        }
        Expression::ArrayAccess(access) => inner(access.array),
        Expression::ArrayAppend(append) => inner(append.array),
        Expression::Access(Access::Property(access)) => inner(access.object),
        Expression::Access(Access::NullSafeProperty(access)) => inner(access.object),
        Expression::Access(Access::StaticProperty(_)) => Some((Root::Static, 1)),
        _ => None,
    };
}

fn indirect(target: &Expression<'_>) -> bool {
    return match target.unparenthesized() {
        Expression::Variable(Variable::Indirect(_) | Variable::Nested(_)) => true,
        Expression::ArrayAccess(access) => indirect(access.array),
        Expression::ArrayAppend(append) => indirect(append.array),
        Expression::UnaryPrefix(unary) => indirect(unary.operand),
        _ => false,
    };
}

fn named<'arena>(node: Node<'_, 'arena>, found: &mut Vec<Root<'arena>>, indirect: &mut bool) {
    match node {
        Node::DirectVariable(variable) => found.push(Root::Variable(variable.name)),
        Node::IndirectVariable(_) | Node::NestedVariable(_) => *indirect = true,
        _ => {}
    }
    node.visit_children(|child| named(child, found, indirect));
}

fn destructured<'arena>(target: &Expression<'arena>) -> Option<(Vec<Root<'arena>>, bool)> {
    if !matches!(
        target.unparenthesized(),
        Expression::Array(_) | Expression::List(_)
    ) {
        return None;
    }
    let mut found = Vec::new();
    let mut indirect = false;
    named(Node::Expression(target), &mut found, &mut indirect);
    return Some((found, indirect));
}

const fn referenced<'ast, 'arena>(
    expression: &'ast Expression<'arena>,
) -> Option<&'ast Expression<'arena>> {
    return match expression.unparenthesized() {
        Expression::UnaryPrefix(unary) if unary.operator.is_reference() => Some(unary.operand),
        _ => None,
    };
}

fn arguments<'ast, 'arena>(
    list: &'ast ArgumentList<'arena>,
) -> impl Iterator<Item = &'ast Expression<'arena>> {
    return list.arguments.iter().map(|argument| {
        return match argument {
            Argument::Positional(positional) => positional.value,
            Argument::Named(named) => named.value,
        };
    });
}

fn declare_parameters<'arena>(
    list: &FunctionLikeParameterList<'arena>,
    metadata: Option<&FunctionLikeMetadata>,
    untyped: Taint,
    collected: &mut Collected<'_, 'arena>,
) {
    for (position, parameter) in list.parameters.iter().enumerate() {
        let taint = metadata
            .and_then(|metadata| return metadata.parameters.get(position))
            .map_or(Taint::VALUE, |declared_parameter| {
                return declared(
                    declared_parameter.type_declaration_metadata.as_ref(),
                    declared_parameter.type_metadata.as_ref(),
                    untyped,
                );
            });
        collected.declare(Root::Variable(parameter.variable.name), taint);
    }
}

struct Collector<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
    metadata: &'c CodebaseMetadata,
    file: &'c File,
}

impl<'arena> Collector<'_, 'arena> {
    fn closure(&self, span: Span) -> Option<&FunctionLikeMetadata> {
        return self.metadata.get_closure_at(self.file, span);
    }

    fn bind_callbacks<'ast>(
        &self,
        object: Option<&'ast Expression<'arena>>,
        list: &'ast ArgumentList<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let values: Vec<&'ast Expression<'arena>> = arguments(list).collect();
        for (position, value) in values.iter().enumerate() {
            let (span, parameters) = match value.unparenthesized() {
                Expression::Closure(closure) => (closure.span(), &closure.parameter_list),
                Expression::ArrowFunction(arrow) => (arrow.span(), &arrow.parameter_list),
                _ => continue,
            };
            collected.callbacks.insert(span.start.offset);
            let metadata = self.closure(span);
            let parameters = parameters
                .parameters
                .iter()
                .enumerate()
                .map(|(index, parameter)| {
                    let native = metadata
                        .and_then(|metadata| return metadata.parameters.get(index))
                        .and_then(|declared_parameter| {
                            return declared_parameter.type_declaration_metadata.as_ref();
                        });
                    return (
                        Root::Variable(parameter.variable.name),
                        verified_non_null(native),
                    );
                })
                .collect();
            let inputs = object
                .into_iter()
                .chain(
                    values
                        .iter()
                        .enumerate()
                        .filter(|(index, _)| return *index != position)
                        .map(|(_, input)| return *input),
                )
                .collect();
            collected.bind(Bound { parameters, inputs });
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collected<'ast, 'arena>> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.enter_class(class.span(), Some(self.names.get(&class.name)));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.classes.pop();
    }

    fn walk_in_interface(
        &self,
        interface: &'ast Interface<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter_class(interface.span(), Some(self.names.get(&interface.name)));
    }

    fn walk_out_interface(
        &self,
        _: &'ast Interface<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.enter_class(used.span(), Some(self.names.get(&used.name)));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.classes.pop();
    }

    fn walk_in_enum(
        &self,
        enumeration: &'ast Enum<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter_class(enumeration.span(), Some(self.names.get(&enumeration.name)));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        class: &'ast AnonymousClass<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter_class(class.span(), None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.classes.pop();
    }

    fn walk_in_function(
        &self,
        function: &'ast Function<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter(function.span());
        let metadata = self.metadata.get_function(self.names.get(&function.name));
        declare_parameters(&function.parameter_list, metadata, Taint::VALUE, collected);
    }

    fn walk_out_function(
        &self,
        _: &'ast Function<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.leave();
    }

    fn walk_in_method(
        &self,
        method: &'ast Method<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter(method.span());
        let metadata = collected
            .class()
            .and_then(|class| return self.metadata.get_method(class, method.name.value));
        declare_parameters(&method.parameter_list, metadata, Taint::VALUE, collected);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.leave();
    }

    fn walk_in_property_hook(
        &self,
        hook: &'ast PropertyHook<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter(hook.span());
        collected.overwrite_everything();
    }

    fn walk_out_property_hook(
        &self,
        _: &'ast PropertyHook<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.leave();
    }

    fn walk_in_closure(
        &self,
        closure: &'ast Closure<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let metadata = self.closure(closure.span());
        let untyped = collected.untyped(closure.span());
        declare_parameters(&closure.parameter_list, metadata, untyped, collected);
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let metadata = self.closure(arrow.span());
        let untyped = collected.untyped(arrow.span());
        declare_parameters(&arrow.parameter_list, metadata, untyped, collected);
    }

    fn walk_in_global(
        &self,
        global: &'ast Global<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        for variable in &global.variables {
            match variable {
                Variable::Direct(direct) => {
                    collected.declare(Root::Variable(direct.name), Taint::VALUE);
                }
                Variable::Indirect(_) | Variable::Nested(_) => collected.overwrite_everything(),
            }
        }
    }

    fn walk_in_function_call(
        &self,
        call: &'ast FunctionCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if let Expression::Identifier(identifier) = call.function
            && identifier
                .value()
                .rsplit(|byte| return *byte == b'\\')
                .next()
                .is_some_and(|name| {
                    return name.eq_ignore_ascii_case(EXTRACT);
                })
        {
            collected.overwrite_everything();
        }
        self.bind_callbacks(None, &call.argument_list, collected);
    }

    fn walk_in_method_call(
        &self,
        call: &'ast MethodCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        self.bind_callbacks(Some(call.object), &call.argument_list, collected);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        self.bind_callbacks(Some(call.object), &call.argument_list, collected);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        self.bind_callbacks(None, &call.argument_list, collected);
    }

    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if indirect(assignment.lhs) {
            collected.overwrite_everything();
            return;
        }
        if let Some((roots, overwrites)) = destructured(assignment.lhs) {
            if overwrites {
                collected.overwrite_everything();
            }
            collected.assign(Assigned {
                roots,
                levels: 0,
                source: Source::Destructured,
            });
            return;
        }
        let Some((target, levels)) = root(assignment.lhs) else {
            return;
        };
        let simple = levels == 0 && matches!(assignment.operator, AssignmentOperator::Assign(_));
        let value = referenced(assignment.rhs).filter(|_| return simple);
        collected.assign(Assigned {
            roots: vec![target],
            levels,
            source: Source::Read(value.unwrap_or(assignment.rhs)),
        });
        if let Some((aliased, inside)) = value.and_then(root) {
            collected.assign(Assigned {
                roots: vec![aliased],
                levels: inside,
                source: Source::Read(assignment.lhs),
            });
        }
    }

    fn walk_in_foreach(
        &self,
        foreach: &'ast Foreach<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let targets = foreach
            .target
            .key()
            .into_iter()
            .chain([foreach.target.value()]);
        for target in targets {
            if indirect(target) {
                collected.overwrite_everything();
                continue;
            }
            if let Some((roots, overwrites)) = destructured(target) {
                if overwrites {
                    collected.overwrite_everything();
                }
                collected.assign(Assigned {
                    roots,
                    levels: 0,
                    source: Source::Destructured,
                });
                continue;
            }
            let written = referenced(target);
            if let Some((variable, levels)) = root(written.unwrap_or(target)) {
                collected.assign(Assigned {
                    roots: vec![variable],
                    levels,
                    source: Source::Element(foreach.expression),
                });
            }
            if let (Some(written), Some((iterated, levels))) = (written, root(foreach.expression)) {
                collected.assign(Assigned {
                    roots: vec![iterated],
                    levels: levels.saturating_add(1),
                    source: Source::Read(written),
                });
            }
        }
    }
}

fn present(artifacts: &AnalysisArtifacts, access: &ArrayAccess<'_>) -> bool {
    let (Some(array), Some(index)) = (
        artifacts.get_expression_type(access.array),
        artifacts.get_expression_type(access.index),
    ) else {
        return false;
    };
    let key = if let Some(key) = index.get_single_literal_int_value() {
        ArrayKey::Integer(key)
    } else if let Some(key) = index.get_single_literal_string_value() {
        ArrayKey::String(key.into())
    } else {
        return false;
    };
    return !array.types.is_empty()
        && array.types.iter().all(|atomic| {
            let required = match (atomic, &key) {
                (TAtomic::Array(TArray::Keyed(keyed)), _) => keyed
                    .known_items
                    .as_deref()
                    .and_then(|items| return items.get(&key))
                    .map(|(optional, _)| return !optional),
                (TAtomic::Array(TArray::List(list)), ArrayKey::Integer(position)) => {
                    usize::try_from(*position).ok().and_then(|position| {
                        return list
                            .known_elements
                            .as_deref()
                            .and_then(|elements| return elements.get(&position))
                            .map(|(optional, _)| return !optional);
                    })
                }
                _ => None,
            };
            return required == Some(true);
        });
}

struct Roots<'arena> {
    taints: BTreeMap<Root<'arena>, Taint>,
    everything: bool,
}

impl<'arena> Roots<'arena> {
    fn of(&self, root: Root<'arena>) -> Taint {
        if self.everything && matches!(root, Root::Variable(_)) {
            return Taint::VALUE;
        }
        return self.taints.get(&root).copied().unwrap_or_default();
    }

    fn raise(&mut self, root: Root<'arena>, taint: Taint) -> bool {
        let current = self.taints.entry(root).or_default();
        if taint <= *current {
            return false;
        }
        *current = taint;
        return true;
    }
}

pub(crate) struct Lookups<'a, 'arena> {
    project: &'a HashSet<FileId>,
    artifacts: &'a AnalysisArtifacts,
    metadata: &'a CodebaseMetadata,
    names: &'a ResolvedNames<'arena>,
    owners: Vec<(Span, &'arena [u8])>,
    scopes: Vec<(Span, Roots<'arena>)>,
}

impl<'a, 'arena> Lookups<'a, 'arena> {
    pub(crate) fn of(
        program: &Program<'arena>,
        names: &'a ResolvedNames<'arena>,
        artifacts: &'a AnalysisArtifacts,
        metadata: &'a CodebaseMetadata,
        file: &File,
        project: &'a HashSet<FileId>,
    ) -> Self {
        let mut collected = Collected {
            open: Vec::new(),
            scopes: Vec::new(),
            classes: Vec::new(),
            owners: Vec::new(),
            callbacks: BTreeSet::new(),
        };
        collected.enter(program.span());
        Collector {
            names,
            metadata,
            file,
        }
        .walk_program(program, &mut collected);
        let mut lookups = Self {
            project,
            artifacts,
            metadata,
            names,
            owners: collected.owners,
            scopes: Vec::with_capacity(collected.scopes.len()),
        };
        for scope in &collected.scopes {
            let roots = lookups.settle(scope);
            lookups.scopes.push((scope.span, roots));
        }
        return lookups;
    }

    fn settle(&self, scope: &Scope<'_, 'arena>) -> Roots<'arena> {
        let mut roots = Roots {
            taints: BTreeMap::new(),
            everything: scope.everything,
        };
        for &(root, taint) in &scope.declared {
            roots.raise(root, taint);
        }
        loop {
            let mut changed = false;
            for assignment in &scope.assigned {
                let taint = match assignment.source {
                    Source::Destructured => Taint::VALUE,
                    Source::Read(source) => self.taint(Node::Expression(source), &roots),
                    Source::Element(source) => self.taint(Node::Expression(source), &roots).read(),
                }
                .deeper(assignment.levels);
                for &root in &assignment.roots {
                    changed |= roots.raise(root, taint);
                }
            }
            for bound in &scope.bound {
                let fed = bound
                    .inputs
                    .iter()
                    .map(|input| return self.taint(Node::Expression(input), &roots))
                    .max()
                    .unwrap_or_default();
                if fed == Taint::CLEAN {
                    continue;
                }
                for &(root, verified) in &bound.parameters {
                    let taint = if verified {
                        fed.read().non_null()
                    } else {
                        fed.read()
                    };
                    changed |= roots.raise(root, taint);
                }
            }
            if !changed {
                return roots;
            }
        }
    }

    fn children(&self, node: Node<'_, 'arena>, roots: &Roots<'arena>) -> Taint {
        let mut found = Taint::CLEAN;
        node.visit_children(|child| {
            if found < Taint::VALUE {
                found = found.max(self.taint(child, roots));
            }
        });
        return found;
    }

    fn returned(&self, node: Node<'_, 'arena>, roots: &Roots<'arena>) -> Taint {
        return match node {
            Node::Return(statement) => statement
                .value
                .map_or(Taint::CLEAN, |value| return self.expression(value, roots)),
            Node::YieldValue(yielded) => yielded
                .value
                .map_or(Taint::CLEAN, |value| return self.expression(value, roots)),
            Node::YieldPair(yielded) => self
                .expression(yielded.key, roots)
                .max(self.expression(yielded.value, roots)),
            Node::YieldFrom(yielded) => self.expression(yielded.iterator, roots).read(),
            Node::Closure(_)
            | Node::ArrowFunction(_)
            | Node::Function(_)
            | Node::Class(_)
            | Node::AnonymousClass(_) => Taint::CLEAN,
            _ => {
                let mut found = Taint::CLEAN;
                node.visit_children(|child| {
                    found = found.max(self.returned(child, roots));
                });
                found
            }
        };
    }

    fn expression(&self, expression: &Expression<'arena>, roots: &Roots<'arena>) -> Taint {
        return self.taint(Node::Expression(expression), roots);
    }

    fn taint(&self, node: Node<'_, 'arena>, roots: &Roots<'arena>) -> Taint {
        return match node {
            Node::ArrayAccess(access) => {
                if !present(self.artifacts, access) {
                    return Taint::VALUE;
                }
                let index = if self.expression(access.index, roots) == Taint::VALUE {
                    Taint::VALUE
                } else {
                    Taint::CLEAN
                };
                self.expression(access.array, roots).read().max(index)
            }
            Node::DirectVariable(variable) => roots.of(Root::Variable(variable.name)),
            Node::IndirectVariable(_) | Node::NestedVariable(_) => Taint::VALUE,
            Node::PropertyAccess(access) => self.property(access.object, &access.property, roots),
            Node::NullSafePropertyAccess(access) => {
                self.property(access.object, &access.property, roots)
            }
            Node::StaticPropertyAccess(access) => {
                let declared = match &access.property {
                    Variable::Direct(property) => {
                        self.classes_of(access.class)
                            .map_or(Taint::VALUE, |classes| {
                                return classes
                                    .iter()
                                    .map(|class| {
                                        return self.declared_property(class, property.name);
                                    })
                                    .max()
                                    .unwrap_or(Taint::VALUE);
                            })
                    }
                    Variable::Indirect(_) | Variable::Nested(_) => Taint::VALUE,
                };
                roots.of(Root::Static).read().max(declared)
            }
            Node::FunctionCall(call) => {
                let inputs = self.inputs(None, &call.argument_list, roots);
                let callee: Vec<&FunctionLikeMetadata> = match call.function {
                    Expression::Identifier(identifier) => {
                        self.function(identifier).into_iter().collect()
                    }
                    _ => Vec::new(),
                };
                self.called(inputs, callee.as_slice())
            }
            Node::MethodCall(call) => {
                self.method_call(call.object, &call.method, &call.argument_list, roots)
            }
            Node::NullSafeMethodCall(call) => {
                self.method_call(call.object, &call.method, &call.argument_list, roots)
            }
            Node::StaticMethodCall(call) => {
                let inputs = self
                    .inputs(None, &call.argument_list, roots)
                    .max(self.class_expression(call.class, roots));
                let callees: Vec<&FunctionLikeMetadata> =
                    match (&call.method, self.classes_of(call.class)) {
                        (ClassLikeMemberSelector::Identifier(method), Some(classes)) => classes
                            .iter()
                            .filter_map(|class| {
                                return self.metadata.get_declaring_method(class, method.value);
                            })
                            .collect(),
                        _ => Vec::new(),
                    };
                self.called(inputs, &callees)
            }
            Node::Closure(closure) => self.returned(Node::Block(&closure.body), roots).contained(),
            Node::ArrowFunction(arrow) => self.expression(arrow.expression, roots).contained(),
            Node::Array(_) | Node::LegacyArray(_) | Node::List(_) | Node::Instantiation(_) => {
                self.children(node, roots).contained()
            }
            Node::Binary(binary) if binary.operator.is_null_coalesce() => self
                .expression(binary.lhs, roots)
                .non_null()
                .max(self.expression(binary.rhs, roots)),
            Node::Conditional(conditional) => {
                let then = conditional.then.map_or_else(
                    || return self.expression(conditional.condition, roots).non_null(),
                    |then| return self.expression(then, roots),
                );
                then.max(self.expression(conditional.r#else, roots))
            }
            Node::Assignment(assignment) => match assignment.operator {
                AssignmentOperator::Assign(_) => self.expression(assignment.rhs, roots),
                AssignmentOperator::Coalesce(_) => self
                    .expression(assignment.lhs, roots)
                    .non_null()
                    .max(self.expression(assignment.rhs, roots)),
                _ => self.children(node, roots),
            },
            _ => self.children(node, roots),
        };
    }

    fn inputs(
        &self,
        object: Option<&Expression<'arena>>,
        list: &ArgumentList<'arena>,
        roots: &Roots<'arena>,
    ) -> Taint {
        return object
            .into_iter()
            .chain(arguments(list))
            .map(|input| return self.expression(input, roots))
            .max()
            .unwrap_or_default();
    }

    fn class_expression(&self, class: &Expression<'arena>, roots: &Roots<'arena>) -> Taint {
        return match class {
            Expression::Identifier(_)
            | Expression::Self_(_)
            | Expression::Static(_)
            | Expression::Parent(_) => Taint::CLEAN,
            other => self.expression(other, roots),
        };
    }

    fn method_call(
        &self,
        object: &Expression<'arena>,
        method: &ClassLikeMemberSelector<'arena>,
        list: &ArgumentList<'arena>,
        roots: &Roots<'arena>,
    ) -> Taint {
        let inputs = self.inputs(Some(object), list, roots);
        let ClassLikeMemberSelector::Identifier(method) = method else {
            return self.called(inputs, &[]);
        };
        let callees: Vec<&FunctionLikeMetadata> = self
            .objects(object)
            .unwrap_or_default()
            .iter()
            .filter_map(|class| return self.metadata.get_declaring_method(class, method.value))
            .collect();
        return self.called(inputs, &callees);
    }

    fn called(&self, inputs: Taint, callees: &[&FunctionLikeMetadata]) -> Taint {
        let returned = callees
            .iter()
            .filter(|callee| return self.ours(callee.span))
            .map(|callee| {
                return declared(
                    callee.return_type_declaration_metadata.as_ref(),
                    callee.return_type_metadata.as_ref(),
                    Taint::CLEAN,
                );
            })
            .max()
            .unwrap_or_default();
        if inputs == Taint::CLEAN {
            return returned;
        }
        let held = !callees.is_empty()
            && callees
                .iter()
                .all(|callee| return holds_inputs(callee, self.ours(callee.span)));
        let carried = if held {
            inputs.non_null()
        } else {
            Taint::VALUE
        };
        return returned.max(carried);
    }

    fn function(&self, identifier: &Identifier<'arena>) -> Option<&FunctionLikeMetadata> {
        let resolved = self
            .names
            .resolve(identifier)
            .and_then(|name| return self.metadata.get_function(name));
        if resolved.is_some() {
            return resolved;
        }
        return match identifier {
            Identifier::Local(local) => self.metadata.get_function(local.value),
            Identifier::Qualified(_) | Identifier::FullyQualified(_) => None,
        };
    }

    fn objects(&self, object: &Expression<'arena>) -> Option<Vec<&[u8]>> {
        let typed = self.artifacts.get_expression_type(object)?;
        let mut classes = Vec::with_capacity(typed.types.len());
        for atomic in typed.types.iter() {
            match atomic {
                TAtomic::Object(TObject::Named(named)) => classes.push(named.name.as_bytes()),
                TAtomic::Object(TObject::Enum(enumeration)) => {
                    classes.push(enumeration.name.as_bytes());
                }
                TAtomic::Null => {}
                _ => return None,
            }
        }
        return Some(classes);
    }

    fn owner(&self, span: Span) -> Option<&[u8]> {
        return self
            .owners
            .iter()
            .rev()
            .find(|(owner, _)| {
                return owner.start.offset <= span.start.offset
                    && span.end.offset <= owner.end.offset;
            })
            .map(|(_, name)| return *name);
    }

    fn classes_of(&self, class: &Expression<'arena>) -> Option<Vec<&[u8]>> {
        return match class {
            Expression::Identifier(identifier) => {
                self.names.resolve(identifier).map(|name| return vec![name])
            }
            Expression::Self_(_) | Expression::Static(_) => {
                self.owner(class.span()).map(|owner| return vec![owner])
            }
            Expression::Parent(_) => self
                .owner(class.span())
                .and_then(|owner| return self.metadata.get_class_like(owner))
                .and_then(|owner| return owner.direct_parent_class)
                .and_then(|parent| return self.metadata.get_class_like(parent.as_bytes()))
                .map(|parent| return vec![parent.name.as_bytes()]),
            other => self.objects(other),
        };
    }

    fn declared_property(&self, class: &[u8], property: &[u8]) -> Taint {
        let Some(found) = self
            .metadata
            .get_declaring_property(class, property)
            .or_else(|| return self.metadata.get_declaring_magic_property(class, property))
        else {
            return Taint::VALUE;
        };
        let ours = self
            .metadata
            .get_declaring_property_class(class, property)
            .and_then(|declaring| return self.metadata.get_class_like(declaring.as_bytes()))
            .or_else(|| return self.metadata.get_class_like(class))
            .is_none_or(|declaring| return self.ours(declaring.span));
        if !ours {
            return Taint::CLEAN;
        }
        return declared(
            found.type_declaration_metadata.as_ref(),
            found.type_metadata.as_ref(),
            Taint::VALUE,
        );
    }

    fn property(
        &self,
        object: &Expression<'arena>,
        property: &ClassLikeMemberSelector<'arena>,
        roots: &Roots<'arena>,
    ) -> Taint {
        let held = self.expression(object, roots).read();
        let ClassLikeMemberSelector::Identifier(name) = property else {
            return Taint::VALUE;
        };
        let mut variable = Vec::with_capacity(name.value.len().saturating_add(1));
        variable.push(b'$');
        variable.extend_from_slice(name.value);
        let declared = self.objects(object).map_or(Taint::VALUE, |classes| {
            return classes
                .iter()
                .map(|class| return self.declared_property(class, &variable))
                .max()
                .unwrap_or_default();
        });
        return held.max(declared);
    }

    fn ours(&self, span: Span) -> bool {
        return self.project.contains(&span.file_id);
    }

    fn roots(&self, span: Span) -> Option<&Roots<'arena>> {
        return self
            .scopes
            .iter()
            .rev()
            .find(|(scope, _)| {
                return scope.start.offset <= span.start.offset
                    && span.end.offset <= scope.end.offset;
            })
            .map(|(_, roots)| return roots);
    }

    pub(crate) fn may_miss(&self, expression: &Expression<'arena>) -> bool {
        return self
            .roots(expression.span())
            .is_none_or(|roots| return self.expression(expression, roots) == Taint::VALUE);
    }
}
