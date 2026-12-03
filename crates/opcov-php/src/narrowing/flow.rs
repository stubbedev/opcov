use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::sync::Arc;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, ArrowFunction, Assignment,
    AssignmentOperator, Binary, BinaryOperator, Block, Class, ClassLikeMemberSelector, Closure,
    Conditional, DirectVariable, DoWhile, EmptyConstruct, Enum, Expression, For, Foreach,
    ForeachTarget, Function, FunctionCall, FunctionLikeParameter, FunctionLikeParameterList, Goto,
    Hint, IfColonDelimitedBody, IfColonDelimitedBodyElseClause, IfColonDelimitedBodyElseIfClause,
    IfStatementBody, IfStatementBodyElseClause, IfStatementBodyElseIfClause, IndirectVariable,
    IssetConstruct, Label, MatchDefaultArm, MatchExpressionArm, Method, MethodCall, NestedVariable,
    NullSafeMethodCall, NullSafePropertyAccess, Program, PropertyAccess, Return, Statement,
    StaticMethodCall, SwitchDefaultCase, SwitchExpressionCase, Trait, Try, TryCatchClause,
    TryFinallyClause, UnaryPrefix, UnaryPrefixOperator, Variable, While,
};
use mago_syntax::walker::Walker;

use super::bodies::{Bodies, Body, Own};
use super::{Constructed, Held, Narrowed, Narrowing, Slot, slot};
use crate::syntax::{THIS, is_this};
use crate::types::{Classes, Reading, classes_of};

const BUDGET: usize = 16;
const KEPT: usize = 64;
const HELD: &[u8] = b"$this->";
const CONSTRUCTOR: &[u8] = b"__construct";
pub(super) const DYNAMIC_SCOPE: [&[u8]; 4] =
    [b"compact", b"extract", b"get_defined_vars", b"parse_str"];

type Name = Vec<u8>;
type Touch = (Name, Option<Slot>);

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
enum Node {
    Statement,
    Expression,
    Block,
}

#[derive(Debug, Clone, Default)]
struct Var {
    narrowed: BTreeMap<Slot, Vec<String>>,
    poisoned: bool,
}

#[derive(Debug, Clone, Default)]
struct Frame {
    closes: Option<(Node, u32, usize)>,
    touched: BTreeSet<Touch>,
    unpoisoned: BTreeSet<Name>,
}

#[derive(Debug, Clone, Default)]
struct Scope {
    this: Option<String>,
    arrow: Option<BTreeSet<Name>>,
    declared: BTreeMap<Name, Vec<String>>,
    vars: BTreeMap<Name, Var>,
    frames: Vec<Frame>,
}

impl Scope {
    fn touch(&mut self, touch: Touch) {
        if let Some(frame) = self.frames.last_mut() {
            frame.touched.insert(touch);
        }
    }

    fn narrowed(&self, name: &[u8]) -> Option<&BTreeMap<Slot, Vec<String>>> {
        return self
            .vars
            .get(name)
            .filter(|var| return !var.poisoned && !var.narrowed.is_empty())
            .map(|var| return &var.narrowed);
    }

    fn set(&mut self, name: &[u8], slot: Slot, classes: Vec<String>) {
        let var = self.vars.entry(name.to_vec()).or_default();
        if !var.poisoned {
            var.narrowed.insert(slot.clone(), classes);
        }
        self.touch((name.to_vec(), Some(slot)));
    }

    fn remove(&mut self, name: &[u8], slot: &Slot) {
        if let Some(var) = self.vars.get_mut(name) {
            var.narrowed.remove(slot);
        }
        self.touch((name.to_vec(), Some(slot.clone())));
    }

    fn clear(&mut self, name: &[u8]) {
        if let Some(var) = self.vars.get_mut(name) {
            var.narrowed.clear();
        }
        self.touch((name.to_vec(), None));
    }

    fn assign(&mut self, name: &[u8]) {
        self.clear(name);
        self.declared.remove(name);
        let var = self.vars.entry(name.to_vec()).or_default();
        if var.poisoned {
            var.poisoned = false;
            if let Some(frame) = self.frames.last_mut() {
                frame.unpoisoned.insert(name.to_vec());
            }
        }
    }

    fn poison(&mut self, name: &[u8]) {
        self.clear(name);
        self.vars.entry(name.to_vec()).or_default().poisoned = true;
        if name == THIS {
            let held: Vec<Name> = self
                .vars
                .keys()
                .filter(|held| return held.starts_with(HELD))
                .cloned()
                .collect();
            for held in held {
                self.clear(&held);
                self.vars.entry(held).or_default().poisoned = true;
            }
        }
    }

    fn poison_all(&mut self) {
        let names: Vec<Name> = self.vars.keys().cloned().collect();
        for name in names {
            self.poison(&name);
        }
        self.forget_all();
    }

    fn forget_all(&mut self) {
        for var in self.vars.values_mut() {
            var.narrowed.clear();
        }
        self.touch((Vec::new(), None));
    }

    fn forget(&mut self, touched: &BTreeSet<Touch>) {
        for (name, slot) in touched {
            if name.is_empty() {
                for var in self.vars.values_mut() {
                    var.narrowed.clear();
                }
                continue;
            }
            let Some(var) = self.vars.get_mut(name) else {
                continue;
            };
            match slot {
                Some(slot) => {
                    var.narrowed.remove(slot);
                }
                None => var.narrowed.clear(),
            }
        }
    }

    fn push(&mut self, closes: Option<(Node, u32, usize)>) {
        self.frames.push(Frame {
            closes,
            ..Frame::default()
        });
    }

    fn pop(&mut self) {
        let Some(frame) = self.frames.pop() else {
            return;
        };
        self.forget(&frame.touched);
        for name in &frame.unpoisoned {
            self.vars.entry(name.clone()).or_default().poisoned = true;
        }
        if let Some(parent) = self.frames.last_mut() {
            parent.touched.extend(frame.touched);
            parent.unpoisoned.extend(frame.unpoisoned);
        }
    }
}

struct Flow<'f> {
    artifacts: &'f AnalysisArtifacts,
    scopes: Vec<Scope>,
    classes: Vec<Option<String>>,
    pending: HashSet<(Node, u32, u32)>,
    depths: HashMap<Node, usize>,
    allowed: HashSet<(u32, u32)>,
    dry: bool,
    narrowing: Narrowing,
}

const fn key(span: Span) -> (u32, u32) {
    return (span.start.offset, span.end.offset);
}

const fn direct<'e, 'arena>(
    expression: &'e Expression<'arena>,
) -> Option<&'e DirectVariable<'arena>> {
    return match expression.unparenthesized() {
        Expression::Variable(Variable::Direct(variable)) => Some(variable),
        _ => None,
    };
}

fn literal(selector: &ClassLikeMemberSelector<'_>) -> Option<String> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => {
            Some(String::from_utf8_lossy(identifier.value).into_owned())
        }
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

impl<'f> Flow<'f> {
    fn new(artifacts: &'f AnalysisArtifacts) -> Self {
        return Self {
            artifacts,
            scopes: Vec::new(),
            classes: Vec::new(),
            pending: HashSet::new(),
            depths: HashMap::new(),
            allowed: HashSet::new(),
            dry: false,
            narrowing: Narrowing::default(),
        };
    }

    fn scope(&mut self) -> Option<&mut Scope> {
        return self.scopes.last_mut();
    }

    fn allow(&mut self, span: Span) {
        self.allowed.insert(key(span));
    }

    fn register(&mut self, node: Node, span: Span) {
        self.pending
            .insert((node, span.start.offset, span.end.offset));
    }

    fn register_sequence(&mut self, statements: &[Statement<'_>]) {
        if let (Some(first), Some(last)) = (statements.first(), statements.last()) {
            self.pending.insert((
                Node::Statement,
                first.span().start.offset,
                last.span().end.offset,
            ));
        }
    }

    fn enter_node(&mut self, node: Node, span: Span) {
        let depth = self.depths.entry(node).or_default();
        *depth = depth.saturating_add(1);
        let depth = *depth;
        let mut ends: Vec<u32> = self
            .pending
            .iter()
            .filter(|(kind, start, _)| return *kind == node && *start == span.start.offset)
            .map(|(_, _, end)| return *end)
            .collect();
        ends.sort_unstable_by(|left, right| return right.cmp(left));
        for end in ends {
            self.pending.remove(&(node, span.start.offset, end));
            if let Some(scope) = self.scope() {
                scope.push(Some((node, end, depth)));
            }
        }
    }

    fn leave_node(&mut self, node: Node, span: Span) {
        let depth = self.depths.get(&node).copied().unwrap_or_default();
        if let Some(scope) = self.scope() {
            while scope
                .frames
                .last()
                .is_some_and(|frame| return frame.closes == Some((node, span.end.offset, depth)))
            {
                scope.pop();
            }
        }
        if let Some(depth) = self.depths.get_mut(&node) {
            *depth = depth.saturating_sub(1);
        }
    }

    fn push(&mut self) {
        if let Some(scope) = self.scope() {
            scope.push(None);
        }
    }

    fn pop(&mut self) {
        if let Some(scope) = self.scope() {
            scope.pop();
        }
    }

    fn enter_function(
        &mut self,
        this: Option<String>,
        arrow: Option<BTreeSet<Name>>,
        declared: BTreeMap<Name, Vec<String>>,
    ) {
        self.scopes.push(Scope {
            this,
            arrow,
            declared,
            ..Scope::default()
        });
    }

    fn escape(&mut self, name: &[u8]) {
        let mut position = self.scopes.len();
        while let Some(index) = position.checked_sub(1) {
            position = index;
            let Some(scope) = self.scopes.get_mut(index) else {
                return;
            };
            let captured = scope
                .arrow
                .as_ref()
                .map(|parameters| return !parameters.contains(name));
            scope.poison(name);
            if captured != Some(true) {
                return;
            }
        }
    }
}

struct Narrower<'a, 'arena> {
    names: &'a ResolvedNames<'arena>,
    codebase: &'a CodebaseMetadata,
    bodies: &'a Bodies,
    held: &'a Held,
}

fn this_access<'e, 'arena>(
    expression: &'e Expression<'arena>,
) -> Option<(&'e PropertyAccess<'arena>, String)> {
    let Expression::Access(Access::Property(access)) = expression.unparenthesized() else {
        return None;
    };
    if !is_this(access.object.unparenthesized()) {
        return None;
    }
    return literal(&access.property).map(|property| return (access, property));
}

fn tracked(expression: &Expression<'_>) -> Option<Name> {
    if let Some(variable) = direct(expression) {
        return Some(variable.name.to_vec());
    }
    let (_, property) = this_access(expression)?;
    let mut name = HELD.to_vec();
    name.extend_from_slice(property.as_bytes());
    return Some(name);
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Kind {
    Setter(Slot, usize),
    Getter(Slot),
    Other,
}

impl Narrower<'_, '_> {
    fn classes(flow: &Flow<'_>, span: Span, this: Option<&str>) -> Option<Vec<String>> {
        let union = flow.artifacts.get_expression_type(&span)?;
        return match classes_of(union, this, Reading::Objects) {
            Classes::Known(classes) => Some(classes),
            Classes::Open(_) => None,
        };
    }

    fn receivers(flow: &Flow<'_>, object: &Expression<'_>) -> Option<Vec<String>> {
        let name = tracked(object)?;
        let scope = flow.scopes.last()?;
        if name == THIS {
            return scope.this.clone().map(|this| return vec![this]);
        }
        let classes = Self::classes(flow, object.span(), scope.this.as_deref())?;
        return (!classes.is_empty()).then_some(classes);
    }

    fn declared(&self, parameters: &FunctionLikeParameterList<'_>) -> BTreeMap<Name, Vec<String>> {
        return parameters
            .parameters
            .iter()
            .filter_map(|parameter| {
                let classes = self.hinted(parameter.hint.as_ref()?);
                return (!classes.is_empty())
                    .then(|| return (parameter.variable.name.to_vec(), classes));
            })
            .collect();
    }

    fn hinted(&self, hint: &Hint<'_>) -> Vec<String> {
        let mut classes = Vec::new();
        self.collect_classes(hint, &mut classes);
        classes.sort();
        classes.dedup();
        return classes;
    }

    fn collect_classes(&self, hint: &Hint<'_>, classes: &mut Vec<String>) {
        match hint {
            Hint::Identifier(identifier) => {
                let name = String::from_utf8_lossy(
                    self.names
                        .resolve(identifier)
                        .unwrap_or_else(|| return identifier.value()),
                )
                .into_owned();
                let abstract_generic = self
                    .codebase
                    .get_class_like(name.as_bytes())
                    .is_some_and(|class| return !class.template_types.is_empty());
                if !abstract_generic {
                    classes.push(name);
                }
            }
            Hint::Parenthesized(parenthesized) => self.collect_classes(parenthesized.hint, classes),
            Hint::Nullable(nullable) => self.collect_classes(nullable.hint, classes),
            Hint::Union(union) => {
                self.collect_classes(union.left, classes);
                self.collect_classes(union.right, classes);
            }
            Hint::Intersection(intersection) => {
                self.collect_classes(intersection.left, classes);
                self.collect_classes(intersection.right, classes);
            }
            Hint::Null(_)
            | Hint::True(_)
            | Hint::False(_)
            | Hint::Array(_)
            | Hint::Callable(_)
            | Hint::Static(_)
            | Hint::Self_(_)
            | Hint::Parent(_)
            | Hint::Void(_)
            | Hint::Never(_)
            | Hint::Float(_)
            | Hint::Bool(_)
            | Hint::Integer(_)
            | Hint::String(_)
            | Hint::Object(_)
            | Hint::Mixed(_)
            | Hint::Iterable(_) => {}
        }
    }

    fn implementations(&self, class: &str, method: &str) -> Option<Vec<String>> {
        let declaring = self
            .codebase
            .get_declaring_method_class(class.as_bytes(), method.as_bytes())?;
        let mut found = vec![declaring.to_string()];
        let mut descendants: Vec<String> = self
            .codebase
            .get_all_descendants(class.as_bytes())
            .iter()
            .map(ToString::to_string)
            .collect();
        descendants.sort();
        for descendant in descendants {
            if let Some(overriding) = self
                .codebase
                .get_declaring_method_class(descendant.as_bytes(), method.as_bytes())
            {
                found.push(overriding.to_string());
            }
        }
        found.sort_by_key(|class| return class.to_ascii_lowercase());
        found.dedup_by(|left, right| return left.eq_ignore_ascii_case(right));
        return Some(found);
    }

    fn slot(&self, receiver: &str, declaring: &str, property: &str) -> Option<Slot> {
        return slot(self.codebase, receiver, property)
            .or_else(|| return slot(self.codebase, declaring, property));
    }

    fn kind_of(&self, receiver: &str, declaring: &str, method: &str, budget: &mut usize) -> Kind {
        let Some(spent) = budget.checked_sub(1) else {
            return Kind::Other;
        };
        *budget = spent;
        return match self.bodies.of(declaring, method) {
            Some(Body::Sets {
                property,
                parameter,
            }) => self
                .slot(receiver, declaring, property)
                .map_or(Kind::Other, |slot| return Kind::Setter(slot, *parameter)),
            Some(Body::Gets { property }) => self
                .slot(receiver, declaring, property)
                .map_or(Kind::Other, Kind::Getter),
            Some(Body::Delegates { method, arguments }) => {
                match self.kind(&[receiver.to_owned()], method, budget) {
                    Kind::Setter(slot, position) => {
                        arguments.get(position).map_or(Kind::Other, |parameter| {
                            return Kind::Setter(slot, *parameter);
                        })
                    }
                    other => other,
                }
            }
            Some(Body::Keeps { .. } | Body::Opaque) | None => Kind::Other,
        };
    }

    fn kind(&self, receivers: &[String], method: &str, budget: &mut usize) -> Kind {
        let mut found: Option<Kind> = None;
        for receiver in receivers {
            let Some(implementations) = self.implementations(receiver, method) else {
                return Kind::Other;
            };
            for declaring in implementations {
                let kind = self.kind_of(receiver, &declaring, method, budget);
                if kind == Kind::Other || found.as_ref().is_some_and(|seen| return *seen != kind) {
                    return Kind::Other;
                }
                found = Some(kind);
            }
        }
        return found.unwrap_or(Kind::Other);
    }

    fn keeps_body(
        &self,
        receiver: &str,
        declaring: &str,
        method: &str,
        kept: &Slot,
        visited: &mut BTreeSet<(String, String)>,
        budget: &mut usize,
    ) -> bool {
        if !visited.insert((declaring.to_ascii_lowercase(), method.to_ascii_lowercase())) {
            return true;
        }
        let Some(spent) = budget.checked_sub(1) else {
            return false;
        };
        *budget = spent;
        return match self.bodies.of(declaring, method) {
            Some(Body::Sets { property, .. }) => {
                self.slot(receiver, declaring, property).as_ref() != Some(kept)
            }
            Some(Body::Gets { .. }) => true,
            Some(Body::Delegates { method, .. }) => {
                self.keeps(receiver, method, kept, visited, budget)
            }
            Some(Body::Keeps { written, calls }) => {
                written.iter().all(|property| {
                    return self.slot(receiver, declaring, property).as_ref() != Some(kept);
                }) && calls.iter().all(|call| {
                    return match call {
                        Own::This(method) => self.keeps(receiver, method, kept, visited, budget),
                        Own::Parent(method) => self
                            .codebase
                            .get_class_like(declaring.as_bytes())
                            .and_then(|class| return class.direct_parent_class)
                            .and_then(|parent| {
                                return self.codebase.get_declaring_method_class(
                                    parent.as_bytes(),
                                    method.as_bytes(),
                                );
                            })
                            .is_some_and(|parent| {
                                return self.keeps_body(
                                    receiver,
                                    &parent.to_string(),
                                    method,
                                    kept,
                                    visited,
                                    budget,
                                );
                            }),
                    };
                })
            }
            Some(Body::Opaque) | None => false,
        };
    }

    fn keeps(
        &self,
        receiver: &str,
        method: &str,
        kept: &Slot,
        visited: &mut BTreeSet<(String, String)>,
        budget: &mut usize,
    ) -> bool {
        let Some(implementations) = self.implementations(receiver, method) else {
            return false;
        };
        return implementations.iter().all(|declaring| {
            return self.keeps_body(receiver, declaring, method, kept, visited, budget);
        });
    }

    fn argument<'e, 'arena>(
        &self,
        arguments: &'e ArgumentList<'arena>,
        receivers: &[String],
        method: &str,
        position: usize,
    ) -> Option<&'e Expression<'arena>> {
        let parameter = receivers.iter().find_map(|receiver| {
            return self
                .codebase
                .get_declaring_method(receiver.as_bytes(), method.as_bytes())
                .and_then(|function| return function.parameters.get(position))
                .map(|parameter| return parameter.name.0.to_string());
        })?;
        let named = parameter.trim_start_matches('$');
        for (index, argument) in arguments.arguments.iter().enumerate() {
            match argument {
                Argument::Positional(positional) if positional.ellipsis.is_some() => return None,
                Argument::Positional(positional) if index == position => {
                    return Some(positional.value);
                }
                Argument::Named(argument) if argument.name.value == named.as_bytes() => {
                    return Some(argument.value);
                }
                Argument::Positional(_) | Argument::Named(_) => {}
            }
        }
        return None;
    }

    fn called(
        &self,
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        span: Span,
        flow: &mut Flow<'_>,
    ) {
        let Some(name) = tracked(object) else {
            return;
        };
        let name = name.as_slice();
        let Some(scope) = flow.scopes.last() else {
            return;
        };
        let narrowed = scope.narrowed(name).cloned().unwrap_or_default();
        let Some(method) = literal(selector) else {
            if let Some(scope) = flow.scope() {
                scope.clear(name);
            }
            return;
        };
        if narrowed.is_empty() && !self.bodies.sets(&method) {
            return;
        }
        let Some(receivers) = Self::receivers(flow, object) else {
            if let Some(scope) = flow.scope() {
                scope.clear(name);
            }
            return;
        };
        let this = scope.this.clone();
        let mut budget = BUDGET;
        match self.kind(&receivers, &method, &mut budget) {
            Kind::Setter(slot, position) => {
                let classes = self
                    .argument(arguments, &receivers, &method, position)
                    .and_then(|value| return Self::classes(flow, value.span(), this.as_deref()));
                let Some(scope) = flow.scope() else {
                    return;
                };
                match classes {
                    Some(classes) => scope.set(name, slot, classes),
                    None => scope.remove(name, &slot),
                }
            }
            Kind::Getter(slot) => {
                if let Some(classes) = narrowed.get(&slot)
                    && !flow.dry
                {
                    flow.narrowing.receivers.insert(key(span), classes.clone());
                }
            }
            Kind::Other => {
                if narrowed.is_empty() {
                    return;
                }
                if !flow.dry {
                    let state: Narrowed = narrowed.clone();
                    flow.narrowing
                        .states
                        .insert(key(object.span()), Arc::new(state));
                }
                let lost: Vec<Slot> = narrowed
                    .keys()
                    .filter(|slot| {
                        return !receivers.iter().all(|receiver| {
                            let mut kept = KEPT;
                            return self.keeps(
                                receiver,
                                &method,
                                slot,
                                &mut BTreeSet::new(),
                                &mut kept,
                            );
                        });
                    })
                    .cloned()
                    .collect();
                if let Some(scope) = flow.scope() {
                    for slot in &lost {
                        scope.remove(name, slot);
                    }
                }
            }
        }
    }

    fn written_property(
        &self,
        lhs: &Expression<'_>,
        rhs: &Expression<'_>,
        assign: bool,
        flow: &mut Flow<'_>,
    ) {
        let Expression::Access(Access::Property(PropertyAccess {
            object, property, ..
        })) = lhs.unparenthesized()
        else {
            return;
        };
        let Some(variable) = direct(object) else {
            return;
        };
        let name = variable.name;
        let this = flow
            .scopes
            .last()
            .and_then(|scope| return scope.this.clone());
        let slots: Option<Vec<Slot>> = literal(property)
            .zip(Self::receivers(flow, object))
            .and_then(|(property, receivers)| {
                return receivers
                    .iter()
                    .map(|receiver| return slot(self.codebase, receiver, &property))
                    .collect();
            });
        let classes = assign
            .then(|| return Self::classes(flow, rhs.span(), this.as_deref()))
            .flatten();
        let Some(scope) = flow.scope() else {
            return;
        };
        let Some(mut slots) = slots else {
            scope.clear(name);
            return;
        };
        slots.sort();
        slots.dedup();
        match (slots.as_slice(), classes) {
            ([slot], Some(classes)) => scope.set(name, slot.clone(), classes),
            (slots, _) => {
                for slot in slots {
                    scope.remove(name, slot);
                }
            }
        }
    }

    fn fetched(
        &self,
        object: &Expression<'_>,
        property: &ClassLikeMemberSelector<'_>,
        span: Span,
        flow: &mut Flow<'_>,
    ) {
        let Some(property) = literal(property) else {
            return;
        };
        if flow.dry {
            return;
        }
        let name: Name = match direct(object) {
            Some(variable) if !is_this(object.unparenthesized()) => variable.name.to_vec(),
            Some(_) => {
                let mut name = HELD.to_vec();
                name.extend_from_slice(property.as_bytes());
                name
            }
            None => return,
        };
        let Some(scope) = flow.scopes.last() else {
            return;
        };
        let Some(narrowed) = scope
            .narrowed(&name)
            .or_else(|| return scope.narrowed(THIS))
        else {
            return;
        };
        let Some(receivers) = Self::receivers(flow, object) else {
            return;
        };
        let found: Option<Vec<&Vec<String>>> = receivers
            .iter()
            .map(|receiver| {
                return slot(self.codebase, receiver, &property)
                    .and_then(|slot| return narrowed.get(&slot));
            })
            .collect();
        let Some(found) = found else {
            return;
        };
        let mut classes: Vec<String> = found.into_iter().flatten().cloned().collect();
        classes.sort();
        classes.dedup();
        flow.narrowing.receivers.insert(key(span), classes);
    }

    fn on_this(&self, method: &str, parent: bool, flow: &mut Flow<'_>) {
        let Some(scope) = flow.scopes.last() else {
            return;
        };
        let Some(narrowed) = scope.narrowed(THIS).cloned() else {
            return;
        };
        let Some(this) = scope.this.clone() else {
            return;
        };
        let inherited = parent
            .then(|| {
                return self
                    .codebase
                    .get_class_like(this.as_bytes())
                    .and_then(|class| return class.direct_parent_class)
                    .and_then(|parent| {
                        return self
                            .codebase
                            .get_declaring_method_class(parent.as_bytes(), method.as_bytes());
                    })
                    .map(|declaring| return declaring.to_string());
            })
            .flatten();
        let lost: Vec<Slot> = narrowed
            .keys()
            .filter(|slot| {
                let visited = &mut BTreeSet::new();
                let mut budget = KEPT;
                return !match (&inherited, parent) {
                    (Some(declaring), _) => {
                        self.keeps_body(&this, declaring, method, slot, visited, &mut budget)
                    }
                    (None, true) => false,
                    (None, false) => self.keeps(&this, method, slot, visited, &mut budget),
                };
            })
            .cloned()
            .collect();
        if let Some(scope) = flow.scope() {
            for slot in &lost {
                scope.remove(THIS, slot);
            }
        }
    }

    fn assigned(&self, expression: &Expression<'_>, flow: &mut Flow<'_>) {
        match expression.unparenthesized() {
            Expression::Variable(Variable::Direct(variable)) => {
                flow.allow(variable.span);
                if let Some(scope) = flow.scope() {
                    scope.assign(variable.name);
                }
            }
            Expression::Array(array) => self.assigned_elements(array.elements.as_slice(), flow),
            Expression::LegacyArray(array) => {
                self.assigned_elements(array.elements.as_slice(), flow);
            }
            Expression::List(list) => self.assigned_elements(list.elements.as_slice(), flow),
            _ => {}
        }
    }

    fn targets(expression: &Expression<'_>, flow: &mut Flow<'_>) {
        let elements = match expression.unparenthesized() {
            Expression::Variable(Variable::Direct(variable)) => {
                flow.allow(variable.span);
                return;
            }
            Expression::Array(array) => array.elements.as_slice(),
            Expression::LegacyArray(array) => array.elements.as_slice(),
            Expression::List(list) => list.elements.as_slice(),
            _ => return,
        };
        for element in elements {
            match element {
                ArrayElement::KeyValue(pair) => Self::targets(pair.value, flow),
                ArrayElement::Value(value) => Self::targets(value.value, flow),
                ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {}
            }
        }
    }

    fn assigned_elements(&self, elements: &[ArrayElement<'_>], flow: &mut Flow<'_>) {
        for element in elements {
            match element {
                ArrayElement::KeyValue(pair) => self.assigned(pair.value, flow),
                ArrayElement::Value(value) => self.assigned(value.value, flow),
                ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {}
            }
        }
    }

    fn loop_entered<F>(&self, flow: &mut Flow<'_>, walk: F)
    where
        F: FnOnce(&Self, &mut Flow<'_>),
    {
        if !flow.dry
            && let Some(scope) = flow.scopes.last()
        {
            let mut dry = Flow {
                scopes: vec![Scope {
                    frames: vec![Frame::default()],
                    ..scope.clone()
                }],
                classes: flow.classes.clone(),
                dry: true,
                ..Flow::new(flow.artifacts)
            };
            walk(self, &mut dry);
            let touched = dry
                .scopes
                .first()
                .and_then(|scope| return scope.frames.first())
                .map_or_else(BTreeSet::new, |frame| return frame.touched.clone());
            if let Some(scope) = flow.scope() {
                scope.forget(&touched);
                for touch in touched {
                    scope.touch(touch);
                }
            }
        }
        flow.push();
    }
}

impl<'ast, 'arena, 'f> Walker<'ast, 'arena, Flow<'f>> for Narrower<'_, 'arena> {
    fn walk_in_statement(&self, statement: &'ast Statement<'arena>, flow: &mut Flow<'f>) {
        flow.enter_node(Node::Statement, statement.span());
    }

    fn walk_out_statement(&self, statement: &'ast Statement<'arena>, flow: &mut Flow<'f>) {
        flow.leave_node(Node::Statement, statement.span());
    }

    fn walk_in_expression(&self, expression: &'ast Expression<'arena>, flow: &mut Flow<'f>) {
        flow.enter_node(Node::Expression, expression.span());
    }

    fn walk_out_expression(&self, expression: &'ast Expression<'arena>, flow: &mut Flow<'f>) {
        flow.leave_node(Node::Expression, expression.span());
    }

    fn walk_in_block(&self, block: &'ast Block<'arena>, flow: &mut Flow<'f>) {
        flow.enter_node(Node::Block, block.span());
    }

    fn walk_out_block(&self, block: &'ast Block<'arena>, flow: &mut Flow<'f>) {
        flow.leave_node(Node::Block, block.span());
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, flow: &mut Flow<'f>) {
        flow.classes.push(Some(
            String::from_utf8_lossy(self.names.resolve(&class.name).unwrap_or(class.name.value))
                .into_owned(),
        ));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, flow: &mut Flow<'f>) {
        flow.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, flow: &mut Flow<'f>) {
        flow.classes.push(Some(
            String::from_utf8_lossy(
                self.names
                    .resolve(&enumeration.name)
                    .unwrap_or(enumeration.name.value),
            )
            .into_owned(),
        ));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, flow: &mut Flow<'f>) {
        flow.classes.pop();
    }

    fn walk_in_trait(&self, _: &'ast Trait<'arena>, flow: &mut Flow<'f>) {
        flow.classes.push(None);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, flow: &mut Flow<'f>) {
        flow.classes.pop();
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, flow: &mut Flow<'f>) {
        flow.classes.push(None);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, flow: &mut Flow<'f>) {
        flow.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, flow: &mut Flow<'f>) {
        let instance = !method
            .modifiers
            .iter()
            .any(|modifier| return modifier.is_static());
        let this = instance
            .then(|| return flow.classes.last().cloned().flatten())
            .flatten();
        let constructor = method.name.value.eq_ignore_ascii_case(CONSTRUCTOR);
        let seeds = this
            .as_deref()
            .filter(|_| return !constructor)
            .map_or(&[][..], |class| {
                return self.held.seeds(self.codebase, class);
            });
        flow.enter_function(this, None, BTreeMap::new());
        if let Some(scope) = flow.scope() {
            for (property, narrowed) in seeds {
                let mut name = HELD.to_vec();
                name.extend_from_slice(property.as_bytes());
                scope.vars.insert(
                    name,
                    Var {
                        narrowed: narrowed.clone(),
                        poisoned: false,
                    },
                );
            }
        }
    }

    fn walk_out_method(&self, method: &'ast Method<'arena>, flow: &mut Flow<'f>) {
        let Some(scope) = flow.scopes.pop() else {
            return;
        };
        if flow.dry || !method.name.value.eq_ignore_ascii_case(CONSTRUCTOR) {
            return;
        }
        let Some(class) = scope.this else {
            return;
        };
        for (name, var) in scope.vars {
            let Some(property) = name.strip_prefix(HELD) else {
                continue;
            };
            if var.poisoned || var.narrowed.is_empty() {
                continue;
            }
            flow.narrowing.constructed.push(Constructed {
                class: class.clone(),
                property: String::from_utf8_lossy(property).into_owned(),
                narrowed: var.narrowed,
            });
        }
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, flow: &mut Flow<'f>) {
        flow.enter_function(None, None, BTreeMap::new());
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, flow: &mut Flow<'f>) {
        flow.scopes.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, flow: &mut Flow<'f>) {
        if closure.r#static.is_none() {
            flow.escape(THIS);
        }
        for variable in closure
            .use_clause
            .iter()
            .flat_map(|clause| return clause.variables.iter())
        {
            flow.escape(variable.variable.name);
        }
        flow.enter_function(None, None, self.declared(&closure.parameter_list));
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, flow: &mut Flow<'f>) {
        flow.scopes.pop();
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, flow: &mut Flow<'f>) {
        if arrow.r#static.is_none() {
            flow.escape(THIS);
        }
        let parameters: BTreeSet<Name> = arrow
            .parameter_list
            .parameters
            .iter()
            .map(|parameter| return parameter.variable.name.to_vec())
            .collect();
        flow.enter_function(None, Some(parameters), self.declared(&arrow.parameter_list));
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, flow: &mut Flow<'f>) {
        flow.scopes.pop();
    }

    fn walk_in_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.allow(parameter.variable.span);
    }

    fn walk_in_if_statement_body(&self, body: &'ast IfStatementBody<'arena>, flow: &mut Flow<'f>) {
        flow.register(Node::Statement, body.statement.span());
    }

    fn walk_in_if_statement_body_else_if_clause(
        &self,
        _: &'ast IfStatementBodyElseIfClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.push();
    }

    fn walk_out_if_statement_body_else_if_clause(
        &self,
        _: &'ast IfStatementBodyElseIfClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_if_statement_body_else_clause(
        &self,
        _: &'ast IfStatementBodyElseClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.push();
    }

    fn walk_out_if_statement_body_else_clause(
        &self,
        _: &'ast IfStatementBodyElseClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_if_colon_delimited_body(
        &self,
        body: &'ast IfColonDelimitedBody<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.register_sequence(body.statements.as_slice());
    }

    fn walk_in_if_colon_delimited_body_else_if_clause(
        &self,
        _: &'ast IfColonDelimitedBodyElseIfClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.push();
    }

    fn walk_out_if_colon_delimited_body_else_if_clause(
        &self,
        _: &'ast IfColonDelimitedBodyElseIfClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_if_colon_delimited_body_else_clause(
        &self,
        _: &'ast IfColonDelimitedBodyElseClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.push();
    }

    fn walk_out_if_colon_delimited_body_else_clause(
        &self,
        _: &'ast IfColonDelimitedBodyElseClause<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, flow: &mut Flow<'f>) {
        self.loop_entered(flow, |walker, dry| walker.walk_foreach(foreach, dry));
        match &foreach.target {
            ForeachTarget::Value(target) => self.assigned(target.value, flow),
            ForeachTarget::KeyValue(target) => {
                self.assigned(target.key, flow);
                self.assigned(target.value, flow);
            }
        }
    }

    fn walk_out_foreach(&self, _: &'ast Foreach<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_for(&self, statement: &'ast For<'arena>, flow: &mut Flow<'f>) {
        self.loop_entered(flow, |walker, dry| walker.walk_for(statement, dry));
    }

    fn walk_out_for(&self, _: &'ast For<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_while(&self, statement: &'ast While<'arena>, flow: &mut Flow<'f>) {
        self.loop_entered(flow, |walker, dry| walker.walk_while(statement, dry));
    }

    fn walk_out_while(&self, _: &'ast While<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_do_while(&self, statement: &'ast DoWhile<'arena>, flow: &mut Flow<'f>) {
        self.loop_entered(flow, |walker, dry| walker.walk_do_while(statement, dry));
    }

    fn walk_out_do_while(&self, _: &'ast DoWhile<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_try(&self, statement: &'ast Try<'arena>, flow: &mut Flow<'f>) {
        flow.register(Node::Block, statement.block.span());
    }

    fn walk_in_try_catch_clause(&self, _: &'ast TryCatchClause<'arena>, flow: &mut Flow<'f>) {
        flow.push();
    }

    fn walk_out_try_catch_clause(&self, _: &'ast TryCatchClause<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_try_finally_clause(&self, _: &'ast TryFinallyClause<'arena>, flow: &mut Flow<'f>) {
        flow.push();
    }

    fn walk_out_try_finally_clause(&self, _: &'ast TryFinallyClause<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_switch_expression_case(
        &self,
        _: &'ast SwitchExpressionCase<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.push();
    }

    fn walk_out_switch_expression_case(
        &self,
        _: &'ast SwitchExpressionCase<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_switch_default_case(&self, _: &'ast SwitchDefaultCase<'arena>, flow: &mut Flow<'f>) {
        flow.push();
    }

    fn walk_out_switch_default_case(
        &self,
        _: &'ast SwitchDefaultCase<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_match_expression_arm(
        &self,
        _: &'ast MatchExpressionArm<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.push();
    }

    fn walk_out_match_expression_arm(
        &self,
        _: &'ast MatchExpressionArm<'arena>,
        flow: &mut Flow<'f>,
    ) {
        flow.pop();
    }

    fn walk_in_match_default_arm(&self, _: &'ast MatchDefaultArm<'arena>, flow: &mut Flow<'f>) {
        flow.push();
    }

    fn walk_out_match_default_arm(&self, _: &'ast MatchDefaultArm<'arena>, flow: &mut Flow<'f>) {
        flow.pop();
    }

    fn walk_in_goto(&self, _: &'ast Goto<'arena>, flow: &mut Flow<'f>) {
        if let Some(scope) = flow.scope() {
            scope.forget_all();
        }
    }

    fn walk_in_label(&self, _: &'ast Label<'arena>, flow: &mut Flow<'f>) {
        if let Some(scope) = flow.scope() {
            scope.forget_all();
        }
    }

    fn walk_in_conditional(&self, conditional: &'ast Conditional<'arena>, flow: &mut Flow<'f>) {
        if let Some(then) = conditional.then {
            flow.register(Node::Expression, then.span());
        }
        flow.register(Node::Expression, conditional.r#else.span());
    }

    fn walk_in_binary(&self, binary: &'ast Binary<'arena>, flow: &mut Flow<'f>) {
        let operator = &binary.operator;
        if operator.is_logical() || operator.is_null_coalesce() {
            flow.register(Node::Expression, binary.rhs.span());
        }
        if operator.is_identity()
            || operator.is_equality()
            || matches!(operator, BinaryOperator::Instanceof(_))
        {
            for operand in [binary.lhs, binary.rhs] {
                if let Some(variable) = direct(operand) {
                    flow.allow(variable.span);
                }
            }
        }
    }

    fn walk_in_isset_construct(&self, isset: &'ast IssetConstruct<'arena>, flow: &mut Flow<'f>) {
        for value in &isset.values {
            if let Some(variable) = direct(value) {
                flow.allow(variable.span);
            }
        }
    }

    fn walk_in_empty_construct(&self, empty: &'ast EmptyConstruct<'arena>, flow: &mut Flow<'f>) {
        if let Some(variable) = direct(empty.value) {
            flow.allow(variable.span);
        }
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, flow: &mut Flow<'f>) {
        if let Some(variable) = statement.value.and_then(|value| return direct(value)) {
            flow.allow(variable.span);
        }
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, flow: &mut Flow<'f>) {
        if matches!(assignment.operator, AssignmentOperator::Coalesce(_)) {
            flow.register(Node::Expression, assignment.rhs.span());
        }
        match assignment.lhs.unparenthesized() {
            Expression::Variable(Variable::Direct(variable)) => flow.allow(variable.span),
            Expression::Access(Access::Property(access)) => {
                if let Some(variable) = direct(access.object) {
                    flow.allow(variable.span);
                }
                flow.allow(access.span());
            }
            pattern => Self::targets(pattern, flow),
        }
    }

    fn walk_out_assignment(&self, assignment: &'ast Assignment<'arena>, flow: &mut Flow<'f>) {
        let assign = matches!(assignment.operator, AssignmentOperator::Assign(_));
        let referenced = matches!(
            assignment.rhs.unparenthesized(),
            Expression::UnaryPrefix(UnaryPrefix {
                operator: UnaryPrefixOperator::Reference(_),
                ..
            })
        );
        match assignment.lhs.unparenthesized() {
            Expression::Access(Access::Property(_)) => {
                self.written_property(assignment.lhs, assignment.rhs, assign && !referenced, flow);
                if let (Some(name), Some(scope)) = (tracked(assignment.lhs), flow.scopes.last_mut())
                {
                    scope.assign(&name);
                }
            }
            Expression::Variable(Variable::Direct(variable)) if referenced => {
                if let Some(scope) = flow.scope() {
                    scope.poison(variable.name);
                }
            }
            lhs => self.assigned(lhs, flow),
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, flow: &mut Flow<'f>) {
        if let Some(variable) = direct(call.object) {
            flow.allow(variable.span);
        }
        if let Some((access, _)) = this_access(call.object) {
            flow.allow(access.span());
        }
    }

    fn walk_out_method_call(&self, call: &'ast MethodCall<'arena>, flow: &mut Flow<'f>) {
        self.called(
            call.object,
            &call.method,
            &call.argument_list,
            call.span(),
            flow,
        );
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        flow: &mut Flow<'f>,
    ) {
        if let Some(variable) = direct(call.object) {
            flow.allow(variable.span);
        }
        if let Some((access, _)) = this_access(call.object) {
            flow.allow(access.span());
        }
        flow.register(Node::Expression, call.argument_list.span());
    }

    fn walk_out_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        flow: &mut Flow<'f>,
    ) {
        self.called(
            call.object,
            &call.method,
            &call.argument_list,
            call.span(),
            flow,
        );
    }

    fn walk_out_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        flow: &mut Flow<'f>,
    ) {
        if !matches!(
            call.class,
            Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_)
        ) {
            return;
        }
        match literal(&call.method) {
            Some(method) => {
                self.on_this(&method, matches!(call.class, Expression::Parent(_)), flow);
            }
            None => {
                if let Some(scope) = flow.scope() {
                    scope.clear(THIS);
                }
            }
        }
    }

    fn walk_in_property_access(&self, access: &'ast PropertyAccess<'arena>, flow: &mut Flow<'f>) {
        if let Some(variable) = direct(access.object) {
            flow.allow(variable.span);
        }
        if !is_this(access.object.unparenthesized()) || flow.allowed.contains(&key(access.span())) {
            return;
        }
        let Some(property) = literal(&access.property) else {
            return;
        };
        let mut name = HELD.to_vec();
        name.extend_from_slice(property.as_bytes());
        if let Some(scope) = flow.scope() {
            scope.poison(&name);
        }
    }

    fn walk_out_property_access(&self, access: &'ast PropertyAccess<'arena>, flow: &mut Flow<'f>) {
        self.fetched(access.object, &access.property, access.span(), flow);
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        flow: &mut Flow<'f>,
    ) {
        if let Some(variable) = direct(access.object) {
            flow.allow(variable.span);
        }
    }

    fn walk_out_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        flow: &mut Flow<'f>,
    ) {
        self.fetched(access.object, &access.property, access.span(), flow);
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, flow: &mut Flow<'f>) {
        let Expression::Identifier(identifier) = call.function else {
            return;
        };
        let name = identifier.value();
        let short = name
            .rsplit(|byte| return *byte == b'\\')
            .next()
            .unwrap_or(name);
        if DYNAMIC_SCOPE
            .iter()
            .any(|dynamic| return short.eq_ignore_ascii_case(dynamic))
            && let Some(scope) = flow.scope()
        {
            scope.poison_all();
        }
    }

    fn walk_in_construct(
        &self,
        construct: &'ast mago_syntax::cst::Construct<'arena>,
        flow: &mut Flow<'f>,
    ) {
        use mago_syntax::cst::Construct;
        if matches!(
            construct,
            Construct::Eval(_)
                | Construct::Include(_)
                | Construct::IncludeOnce(_)
                | Construct::Require(_)
                | Construct::RequireOnce(_)
        ) && let Some(scope) = flow.scope()
        {
            scope.poison_all();
        }
    }

    fn walk_in_indirect_variable(&self, _: &'ast IndirectVariable<'arena>, flow: &mut Flow<'f>) {
        if let Some(scope) = flow.scope() {
            scope.poison_all();
        }
    }

    fn walk_in_nested_variable(&self, _: &'ast NestedVariable<'arena>, flow: &mut Flow<'f>) {
        if let Some(scope) = flow.scope() {
            scope.poison_all();
        }
    }

    fn walk_in_direct_variable(&self, variable: &'ast DirectVariable<'arena>, flow: &mut Flow<'f>) {
        let Some(scope) = flow.scopes.last() else {
            return;
        };
        let captured = scope
            .arrow
            .as_ref()
            .is_some_and(|parameters| return !parameters.contains(variable.name));
        if captured {
            flow.escape(variable.name);
            return;
        }
        let declared = flow
            .scopes
            .last()
            .and_then(|scope| return scope.declared.get(variable.name).cloned());
        if let Some(classes) = declared {
            flow.narrowing.receivers.insert(key(variable.span), classes);
        }
        if flow.allowed.contains(&key(variable.span)) {
            return;
        }
        if let Some(scope) = flow.scope() {
            scope.poison(variable.name);
        }
    }
}

pub(crate) fn narrow(
    names: &ResolvedNames<'_>,
    program: &Program<'_>,
    codebase: &CodebaseMetadata,
    artifacts: &AnalysisArtifacts,
    bodies: &Bodies,
    held: &Held,
) -> Narrowing {
    let mut flow = Flow::new(artifacts);
    flow.enter_function(None, None, BTreeMap::new());
    Narrower {
        names,
        codebase,
        bodies,
        held,
    }
    .walk_program(program, &mut flow);
    return flow.narrowing;
}

pub(crate) fn keeps(
    codebase: &CodebaseMetadata,
    bodies: &Bodies,
    receiver: &str,
    method: &str,
    kept: &Slot,
) -> bool {
    let held = Held::default();
    let names = ResolvedNames::default();
    let narrower = Narrower {
        names: &names,
        codebase,
        bodies,
        held: &held,
    };
    let mut budget = KEPT;
    return narrower.keeps(receiver, method, kept, &mut BTreeSet::new(), &mut budget);
}
