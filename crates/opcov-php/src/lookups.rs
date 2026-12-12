use std::cell::RefCell;
use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::misc::GenericParent;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{TType, TypeRef};
use mago_database::file::{File, FileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::node::Node;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayAccess, ArrowFunction, Assignment,
    AssignmentOperator, Class, ClassLikeMemberSelector, Closure, DirectVariable, Enum, Expression,
    Foreach, Function, FunctionCall, FunctionLikeParameter, FunctionLikeParameterList, Global,
    HookedProperty, Identifier, Instantiation, Interface, Literal, LiteralString, Method,
    MethodCall, NullSafeMethodCall, PartialApplication, Program, PropertyHook, Return, Static,
    StaticMethodCall, Trait, Variable, YieldFrom, YieldPair, YieldValue,
};
use mago_syntax::walker::Walker;
use mago_word::{Word, word};

use crate::syntax::{CLOSURE, UNSERIALIZERS, function_name};

const EXTRACT: &[u8] = b"extract";
const COMPACT: &[u8] = b"compact";
const GET_DEFINED_VARS: &[u8] = b"get_defined_vars";
const TRAVERSABLE: &[u8] = b"Traversable";
const CONSTRUCTOR: &[u8] = b"__construct";
const SET: &[u8] = b"set";
const VALUE: &[u8] = b"$value";
const THIS: &[u8] = b"$this";

const INVOKING_FUNCTIONS: [&[u8]; 18] = [
    b"array_all",
    b"array_any",
    b"array_filter",
    b"array_find",
    b"array_find_key",
    b"array_map",
    b"array_reduce",
    b"array_walk",
    b"array_walk_recursive",
    b"call_user_func",
    b"call_user_func_array",
    b"forward_static_call",
    b"forward_static_call_array",
    b"iterator_apply",
    b"preg_replace_callback",
    b"uasort",
    b"uksort",
    b"usort",
];
const INVOKING_CLASSES: [&[u8]; 6] = [
    b"Illuminate\\Database\\Concerns\\BuildsQueries",
    b"Illuminate\\Database\\Eloquent\\Collection",
    b"Illuminate\\Support\\Collection",
    b"Illuminate\\Support\\Enumerable",
    b"Illuminate\\Support\\LazyCollection",
    b"Illuminate\\Support\\Traits\\EnumeratesValues",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
struct Taint {
    depth: Option<u8>,
}

impl Taint {
    const CLEAN: Self = Self { depth: None };
    const VALUE: Self = Self { depth: Some(0) };
    const INSIDE: Self = Self { depth: Some(1) };

    const fn at(depth: u8) -> Self {
        return Self { depth: Some(depth) };
    }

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
        return self.read_levels(1);
    }

    fn read_levels(self, levels: u8) -> Self {
        return self.map(|depth| return depth.saturating_sub(levels));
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

fn invokable(parameter: &FunctionLikeParameterMetadata) -> bool {
    return parameter.type_metadata.as_ref().is_some_and(|declared| {
        let types = &declared.type_union.types;
        return types.iter().any(|atomic| return !atomic.is_null())
            && types.iter().all(|atomic| {
                return match atomic {
                    TAtomic::Callable(_) | TAtomic::Null => true,
                    TAtomic::Object(TObject::Named(named)) => named
                        .name
                        .as_bytes()
                        .eq_ignore_ascii_case(CLOSURE.as_bytes()),
                    _ => false,
                };
            });
    });
}

fn keeps_results(parameter: &FunctionLikeParameterMetadata) -> bool {
    return invokable(parameter)
        && parameter.type_metadata.as_ref().is_some_and(|declared| {
            return declared.type_union.types.iter().any(|atomic| {
                let TAtomic::Callable(TCallable::Signature(signature)) = atomic else {
                    return !atomic.is_null();
                };
                return signature.return_type.as_ref().is_none_or(|returned| {
                    return returned.types.iter().any(|returned| {
                        return matches!(
                            returned,
                            TAtomic::GenericParameter(parameter)
                                if matches!(parameter.defining_entity, GenericParent::ClassLike(_))
                        );
                    });
                });
            });
        });
}

fn passes_holder(parameter: &FunctionLikeParameterMetadata, index: usize) -> bool {
    return parameter.type_metadata.as_ref().is_some_and(|declared| {
        let mut callables = declared
            .type_union
            .types
            .iter()
            .filter(|atomic| return !atomic.is_null())
            .peekable();
        return callables.peek().is_some()
            && callables.all(|atomic| {
                let TAtomic::Callable(TCallable::Signature(signature)) = atomic else {
                    return false;
                };
                return signature
                    .get_parameters()
                    .get(index)
                    .and_then(|passed| return passed.get_type_signature())
                    .is_some_and(|passed| return passed.types.iter().all(holder));
            });
    });
}

fn verified_non_null(native: Option<&TypeMetadata>) -> bool {
    return native.is_some_and(|native| return !native.type_union.accepts_null());
}

fn array_values(array: &TArray) -> Vec<&TUnion> {
    return match array {
        TArray::Keyed(keyed) => keyed
            .parameters
            .iter()
            .map(|(_, value)| return value.as_ref())
            .chain(keyed.known_items.iter().flat_map(|items| {
                return items.values().map(|(_, value)| return value);
            }))
            .collect(),
        TArray::List(list) => std::iter::once(list.element_type.as_ref())
            .chain(list.known_elements.iter().flat_map(|elements| {
                return elements.values().map(|(_, value)| return value);
            }))
            .collect(),
    };
}

fn class_template(union: &TUnion) -> bool {
    return union.any_child_node(|node| {
        return matches!(
            node,
            TypeRef::Atomic(TAtomic::GenericParameter(parameter))
                if matches!(parameter.defining_entity, GenericParent::ClassLike(_))
        );
    });
}

fn container(metadata: &CodebaseMetadata, class: &[u8]) -> bool {
    if metadata.is_instance_of(class, TRAVERSABLE) {
        return true;
    }
    return metadata.get_class_like(class).is_some_and(|found| {
        return found.declaring_method_ids.values().any(|method| {
            return metadata.get_method_by_id(method).is_some_and(|method| {
                return method
                    .method_metadata
                    .as_ref()
                    .is_some_and(|method| return !method.is_static)
                    && method
                        .return_type_metadata
                        .as_ref()
                        .is_some_and(|returned| return class_template(&returned.type_union));
            });
        });
    });
}

fn inert(metadata: &CodebaseMetadata, union: &TUnion) -> bool {
    return union.types.iter().all(|atomic| {
        return match atomic {
            TAtomic::Null
            | TAtomic::Void
            | TAtomic::Never
            | TAtomic::Scalar(_)
            | TAtomic::Object(TObject::Enum(_)) => true,
            TAtomic::Object(TObject::Named(named)) => metadata
                .get_class_like(named.name.as_bytes())
                .is_some_and(|class| return class.kind.is_enum()),
            TAtomic::Array(array) => array_values(array)
                .into_iter()
                .all(|value| return inert(metadata, value)),
            _ => false,
        };
    });
}

fn type_arguments(named: &TNamedObject) -> Option<&[TUnion]> {
    let own = named
        .type_parameters
        .as_deref()
        .filter(|arguments| return !arguments.is_empty());
    return own.or_else(|| {
        return named
            .intersection_types
            .iter()
            .flat_map(|intersected| return intersected.iter())
            .find_map(|intersected| {
                let TAtomic::Object(TObject::Named(intersected)) = intersected else {
                    return None;
                };
                return type_arguments(intersected);
            });
    });
}

fn holder(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Object(TObject::Named(named)) => {
            named.is_static
                || named
                    .type_parameters
                    .iter()
                    .flatten()
                    .any(TUnion::has_template_types)
        }
        TAtomic::Array(_) => TUnion::from_atomic(atomic.clone()).has_template_types(),
        TAtomic::Conditional(conditional) => {
            conditional.then.types.iter().all(holder)
                && conditional.otherwise.types.iter().all(holder)
        }
        _ => false,
    };
}

fn unserializes(callee: &FunctionLikeMetadata) -> bool {
    return UNSERIALIZERS
        .iter()
        .any(|name| return callee.name.as_bytes().eq_ignore_ascii_case(name));
}

const fn mutation_free(callee: &FunctionLikeMetadata) -> bool {
    return callee.flags.is_pure() || callee.flags.is_mutation_free();
}

fn carried(callee: &FunctionLikeMetadata, ours: bool, inputs: Taint) -> Taint {
    if let Some(native) = callee.return_type_declaration_metadata.as_ref()
        && !native.type_union.accepts_null()
    {
        if native.type_union.types.iter().all(TAtomic::is_some_scalar) {
            return Taint::CLEAN;
        }
        return inputs.non_null();
    }
    let held = !ours
        && callee
            .return_type_metadata
            .as_ref()
            .is_some_and(|returned| return returned.type_union.types.iter().all(holder));
    if held {
        return inputs.non_null();
    }
    return Taint::VALUE;
}

#[derive(Debug, Clone, Copy)]
enum Slot<'arena> {
    Position(usize),
    Named(&'arena [u8]),
}

impl Slot<'_> {
    fn parameter(self, callee: &FunctionLikeMetadata) -> Option<&FunctionLikeParameterMetadata> {
        let parameters = &callee.parameters;
        return match self {
            Self::Position(position) => parameters.get(position).or_else(|| {
                return parameters
                    .last()
                    .filter(|last| return last.flags.is_variadic());
            }),
            Self::Named(name) => parameters.iter().find(|parameter| {
                return parameter.get_name().0.as_bytes().strip_prefix(b"$") == Some(name);
            }),
        };
    }
}

#[derive(Clone, Copy)]
enum Call<'ast, 'arena> {
    Function(&'ast FunctionCall<'arena>),
    Method(&'ast MethodCall<'arena>),
    NullSafe(&'ast NullSafeMethodCall<'arena>),
    Static(&'ast StaticMethodCall<'arena>),
    New(&'ast Instantiation<'arena>),
}

impl<'ast, 'arena> Call<'ast, 'arena> {
    const fn arguments(self) -> Option<&'ast ArgumentList<'arena>> {
        return match self {
            Self::Function(call) => Some(&call.argument_list),
            Self::Method(call) => Some(&call.argument_list),
            Self::NullSafe(call) => Some(&call.argument_list),
            Self::Static(call) => Some(&call.argument_list),
            Self::New(instantiation) => instantiation.argument_list.as_ref(),
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Root<'arena> {
    Variable(&'arena [u8]),
    Static,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Holder<'arena> {
    Root(Root<'arena>),
    Compacted(&'arena [u8]),
}

impl<'arena> Holder<'arena> {
    fn names(self, root: Root<'arena>) -> bool {
        return match (self, root) {
            (Self::Root(held), _) => held == root,
            (Self::Compacted(name), Root::Variable(variable)) => {
                variable.strip_prefix(b"$") == Some(name)
            }
            (Self::Compacted(_), Root::Static) => false,
        };
    }
}

#[derive(Clone)]
struct Held<'arena> {
    value: Span,
    holders: Vec<(Holder<'arena>, Option<u8>)>,
}

struct Link<'arena> {
    held: Held<'arena>,
    from: Vec<Holder<'arena>>,
    read: u8,
    inside: u8,
}

#[derive(Clone, Copy)]
enum When<'ast, 'arena> {
    Always,
    Returned,
    Passed(Call<'ast, 'arena>),
    Received(Call<'ast, 'arena>, bool),
}

struct Escape<'ast, 'arena> {
    held: Held<'arena>,
    when: When<'ast, 'arena>,
}

struct Sharing<'s, 'arena> {
    escaped: Escaped<'arena>,
    deferred: bool,
    floors: BTreeMap<Root<'arena>, u8>,
    handed: Vec<(Vec<Holder<'arena>>, &'s Held<'arena>)>,
}

struct Escaped<'arena> {
    roots: BTreeMap<Root<'arena>, u8>,
    compacted: BTreeSet<&'arena [u8]>,
    everything: bool,
}

impl<'arena> Escaped<'arena> {
    fn depth(&self, holder: Holder<'arena>) -> Option<u8> {
        if self.everything {
            return Some(0);
        }
        return match holder {
            Holder::Root(root) => {
                if self
                    .compacted
                    .iter()
                    .any(|&name| return Holder::Compacted(name).names(root))
                {
                    return Some(0);
                }
                self.roots.get(&root).copied()
            }
            Holder::Compacted(name) => self.compacted.contains(name).then_some(0),
        };
    }

    fn shallowest(&self, holders: &[Holder<'arena>]) -> Option<u8> {
        return holders
            .iter()
            .filter_map(|&holder| return self.depth(holder))
            .min();
    }

    fn expose(&mut self, holder: Holder<'arena>, depth: u8) -> bool {
        return match holder {
            Holder::Root(root) => {
                let current = self.roots.entry(root).or_insert(u8::MAX);
                if depth >= *current {
                    return false;
                }
                *current = depth;
                true
            }
            Holder::Compacted(name) => self.compacted.insert(name),
        };
    }
}

enum Source<'ast, 'arena> {
    Destructured,
    Read(&'ast Expression<'arena>),
    Element(&'ast Expression<'arena>),
    Written(Call<'ast, 'arena>, Slot<'arena>),
    Stored(Call<'ast, 'arena>),
}

struct Assigned<'ast, 'arena> {
    roots: Vec<Root<'arena>>,
    levels: u8,
    source: Source<'ast, 'arena>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Hint {
    NonNull,
    Untyped,
    Declared,
}

struct Bound<'ast, 'arena> {
    call: Call<'ast, 'arena>,
    slot: Slot<'arena>,
    span: Span,
    parameters: Vec<(Root<'arena>, Hint)>,
    inputs: Vec<&'ast Expression<'arena>>,
    held: Vec<Held<'arena>>,
}

struct Scope<'ast, 'arena> {
    span: Span,
    declared: Vec<(Root<'arena>, Taint)>,
    assigned: Vec<Assigned<'ast, 'arena>>,
    bound: Vec<Bound<'ast, 'arena>>,
    everything: bool,
    escaped: Vec<Root<'arena>>,
    closures: Vec<(Span, Vec<Root<'arena>>)>,
    links: Vec<Link<'arena>>,
    escapes: Vec<Escape<'ast, 'arena>>,
    occurrences: Vec<(Root<'arena>, Span)>,
    exposed: bool,
    generator: bool,
}

struct Collected<'ast, 'arena> {
    open: Vec<usize>,
    scopes: Vec<Scope<'ast, 'arena>>,
    classes: Vec<Word>,
    owners: Vec<(Span, Word)>,
    properties: Vec<&'arena [u8]>,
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
            escaped: Vec::new(),
            closures: Vec::new(),
            links: Vec::new(),
            escapes: Vec::new(),
            occurrences: Vec::new(),
            exposed: false,
            generator: false,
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

    fn expose(&mut self) {
        if let Some(scope) = self.scope() {
            scope.exposed = true;
        }
    }

    fn escape(&mut self, root: Root<'arena>) {
        if let Some(scope) = self.scope() {
            scope.escaped.push(root);
        }
    }

    fn link(&mut self, held: Held<'arena>, from: Vec<Holder<'arena>>, read: u8, inside: u8) {
        if held.holders.is_empty() || from.is_empty() {
            return;
        }
        if let Some(scope) = self.scope() {
            scope.links.push(Link {
                held,
                from,
                read,
                inside,
            });
        }
    }

    fn pass(&mut self, held: Held<'arena>, when: When<'ast, 'arena>) {
        if held.holders.is_empty() {
            return;
        }
        if let Some(scope) = self.scope() {
            scope.escapes.push(Escape { held, when });
        }
    }

    fn occur(&mut self, root: Root<'arena>, span: Span) {
        if let Some(scope) = self.scope() {
            scope.occurrences.push((root, span));
        }
    }

    fn close(&mut self, span: Span, parameters: Vec<Root<'arena>>) {
        if let Some(scope) = self.scope() {
            scope.closures.push((span, parameters));
        }
    }

    fn yields(&mut self) {
        if let Some(scope) = self.scope() {
            scope.generator = true;
        }
    }

    fn enter_class(&mut self, span: Span, name: Word) {
        self.classes.push(name);
        self.owners.push((span, name));
    }

    fn untyped(&self, closure: Span) -> Taint {
        if self.callbacks.contains(&closure.start.offset) {
            return Taint::CLEAN;
        }
        return Taint::VALUE;
    }

    fn class(&self) -> Option<Word> {
        return self.classes.last().copied();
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

fn calls_native(call: &FunctionCall<'_>, name: &[u8]) -> bool {
    return function_name(call.function)
        .is_some_and(|local| return local.eq_ignore_ascii_case(name));
}

fn gather<'arena>(node: Node<'_, 'arena>, found: &mut Vec<Holder<'arena>>, exposed: &mut bool) {
    match node {
        Node::Closure(closure) => {
            let captured = closure
                .use_clause
                .iter()
                .flat_map(|clause| return clause.variables.iter());
            for variable in captured {
                found.push(Holder::Root(Root::Variable(variable.variable.name)));
            }
            return;
        }
        Node::ArrowFunction(arrow) => {
            let parameters = parameter_roots(&arrow.parameter_list);
            let mut used = Vec::new();
            gather(Node::Expression(arrow.expression), &mut used, exposed);
            found.extend(used.into_iter().filter(|holder| {
                return !matches!(holder, Holder::Root(root) if parameters.contains(root));
            }));
            return;
        }
        Node::DirectVariable(variable) => found.push(Holder::Root(Root::Variable(variable.name))),
        Node::IndirectVariable(_) | Node::NestedVariable(_) => *exposed = true,
        Node::FunctionCall(call) if calls_native(call, GET_DEFINED_VARS) => *exposed = true,
        Node::FunctionCall(call) if calls_native(call, COMPACT) => {
            for value in arguments(&call.argument_list) {
                match value.unparenthesized() {
                    Expression::Literal(Literal::String(LiteralString {
                        value: Some(name),
                        ..
                    })) => found.push(Holder::Compacted(name)),
                    _ => *exposed = true,
                }
            }
        }
        _ => {}
    }
    node.visit_children(|child| gather(child, found, exposed));
}

fn parameter_roots<'arena>(list: &FunctionLikeParameterList<'arena>) -> Vec<Root<'arena>> {
    return list
        .parameters
        .iter()
        .map(|parameter| return Root::Variable(parameter.variable.name))
        .collect();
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

fn slotted<'ast, 'arena>(
    list: &'ast ArgumentList<'arena>,
) -> impl Iterator<Item = (Slot<'arena>, &'ast Expression<'arena>)> {
    return list
        .arguments
        .iter()
        .enumerate()
        .map(|(position, argument)| {
            return match argument {
                Argument::Positional(positional) => (Slot::Position(position), positional.value),
                Argument::Named(named) => (Slot::Named(named.name.value), named.value),
            };
        });
}

fn arguments<'ast, 'arena>(
    list: &'ast ArgumentList<'arena>,
) -> impl Iterator<Item = &'ast Expression<'arena>> {
    return slotted(list).map(|(_, value)| return value);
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

    fn holders(value: &Expression<'arena>, collected: &mut Collected<'_, 'arena>) -> Held<'arena> {
        let mut holders = Vec::new();
        Self::reach(value, &mut holders, collected);
        return Held {
            value: value.span(),
            holders,
        };
    }

    fn reach(
        value: &Expression<'arena>,
        holders: &mut Vec<(Holder<'arena>, Option<u8>)>,
        collected: &mut Collected<'_, 'arena>,
    ) {
        if let Some((found, levels)) = root(value) {
            holders.push((Holder::Root(found), Some(levels)));
            return;
        }
        let (object, list) = match value.unparenthesized() {
            Expression::Call(mago_syntax::cst::Call::Method(call)) => {
                (Some(call.object), Some(&call.argument_list))
            }
            Expression::Call(mago_syntax::cst::Call::NullSafeMethod(call)) => {
                (Some(call.object), Some(&call.argument_list))
            }
            _ => (None, None),
        };
        if let Some(object) = object {
            Self::reach(object, holders, collected);
        }
        let mut found = Vec::new();
        let mut exposed = false;
        match list {
            Some(list) => {
                for argument in arguments(list) {
                    gather(Node::Expression(argument), &mut found, &mut exposed);
                }
            }
            None => gather(Node::Expression(value), &mut found, &mut exposed),
        }
        if exposed {
            collected.expose();
        }
        holders.extend(found.into_iter().map(|holder| return (holder, None)));
    }

    fn pass_arguments<'ast>(
        call: Call<'ast, 'arena>,
        receiver: Option<&'ast Expression<'arena>>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if let Some(receiver) = receiver {
            let held = Self::holders(receiver, collected);
            collected.pass(held, When::Received(call, root(receiver).is_some()));
        }
        for value in call.arguments().into_iter().flat_map(arguments) {
            let held = Self::holders(value, collected);
            collected.pass(held, When::Passed(call));
        }
    }

    fn bind_callbacks<'ast>(
        &self,
        call: Call<'ast, 'arena>,
        object: Option<&'ast Expression<'arena>>,
        list: &'ast ArgumentList<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let values: Vec<&'ast Expression<'arena>> = arguments(list).collect();
        for (position, (slot, value)) in slotted(list).enumerate() {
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
                    let declared_parameter =
                        metadata.and_then(|metadata| return metadata.parameters.get(index));
                    let hint = if verified_non_null(declared_parameter.and_then(|declared| {
                        return declared.type_declaration_metadata.as_ref();
                    })) {
                        Hint::NonNull
                    } else if declared_parameter
                        .is_some_and(|declared| return declared.type_metadata.is_none())
                    {
                        Hint::Untyped
                    } else {
                        Hint::Declared
                    };
                    return (Root::Variable(parameter.variable.name), hint);
                })
                .collect();
            let inputs: Vec<&'ast Expression<'arena>> = object
                .into_iter()
                .chain(
                    values
                        .iter()
                        .enumerate()
                        .filter(|(index, _)| return *index != position)
                        .map(|(_, input)| return *input),
                )
                .collect();
            let held = inputs
                .iter()
                .map(|input| return Self::holders(input, collected))
                .collect();
            collected.bind(Bound {
                call,
                slot,
                span,
                parameters,
                inputs,
                held,
            });
        }
    }

    fn write_through<'ast>(
        call: Call<'ast, 'arena>,
        list: &'ast ArgumentList<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        for (slot, value) in slotted(list) {
            if indirect(value) {
                collected.overwrite_everything();
                continue;
            }
            if let Some((target, levels)) = root(value) {
                collected.assign(Assigned {
                    roots: vec![target],
                    levels,
                    source: Source::Written(call, slot),
                });
            }
        }
    }

    fn store_into<'ast>(
        call: Call<'ast, 'arena>,
        receiver: Option<&'ast Expression<'arena>>,
        list: &'ast ArgumentList<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if list.arguments.is_empty() {
            return;
        }
        if receiver.is_some_and(indirect) {
            collected.overwrite_everything();
            return;
        }
        let target = receiver.map_or(Some((Root::Variable(THIS), 0)), root);
        if let Some((target, levels)) = target {
            collected.assign(Assigned {
                roots: vec![target],
                levels,
                source: Source::Stored(call),
            });
        }
    }

    fn hook_value(&self, class: Option<Word>, property: Option<&[u8]>) -> Taint {
        return class
            .zip(property)
            .and_then(|(class, property)| {
                return self.metadata.get_property(class.as_bytes(), property);
            })
            .map_or(Taint::VALUE, |found| {
                return declared(
                    found.type_declaration_metadata.as_ref(),
                    found.type_metadata.as_ref(),
                    Taint::VALUE,
                );
            });
    }

    fn hinted_hook_value(
        &self,
        class: Option<Word>,
        property: Option<&[u8]>,
        hook: &[u8],
    ) -> Taint {
        return class
            .zip(property)
            .and_then(|(class, property)| {
                return self.metadata.get_property(class.as_bytes(), property);
            })
            .and_then(|found| return found.hooks.get(&word(hook)))
            .and_then(|hook| return hook.parameter.as_ref())
            .map_or(Taint::VALUE, |parameter| {
                return declared(
                    parameter.type_declaration_metadata.as_ref(),
                    parameter.type_metadata.as_ref(),
                    Taint::VALUE,
                );
            });
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collected<'ast, 'arena>> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.enter_class(class.span(), word(self.names.get(&class.name)));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.classes.pop();
    }

    fn walk_in_interface(
        &self,
        interface: &'ast Interface<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter_class(interface.span(), word(self.names.get(&interface.name)));
    }

    fn walk_out_interface(
        &self,
        _: &'ast Interface<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.enter_class(used.span(), word(self.names.get(&used.name)));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.classes.pop();
    }

    fn walk_in_enum(
        &self,
        enumeration: &'ast Enum<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter_class(enumeration.span(), word(self.names.get(&enumeration.name)));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        class: &'ast AnonymousClass<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.enter_class(
            class.span(),
            CodebaseMetadata::get_anonymous_class_name(self.file, class.span()),
        );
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
        for parameter in parameter_roots(&function.parameter_list) {
            collected.escape(parameter);
        }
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
        let metadata = collected.class().and_then(|class| {
            return self
                .metadata
                .get_method(class.as_bytes(), method.name.value);
        });
        declare_parameters(&method.parameter_list, metadata, Taint::VALUE, collected);
        for parameter in parameter_roots(&method.parameter_list) {
            collected.escape(parameter);
        }
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collected: &mut Collected<'ast, 'arena>) {
        collected.leave();
    }

    fn walk_in_hooked_property(
        &self,
        property: &'ast HookedProperty<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.properties.push(property.item.variable().name);
    }

    fn walk_out_hooked_property(
        &self,
        _: &'ast HookedProperty<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.properties.pop();
    }

    fn walk_in_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if parameter.hooks.is_some() {
            collected.properties.push(parameter.variable.name);
        }
    }

    fn walk_out_function_like_parameter(
        &self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if parameter.hooks.is_some() {
            collected.properties.pop();
        }
    }

    fn walk_in_property_hook(
        &self,
        hook: &'ast PropertyHook<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let class = collected.class();
        let property = collected.properties.last().copied();
        collected.enter(hook.span());
        match &hook.parameter_list {
            Some(list) => {
                for parameter in &list.parameters {
                    let taint = if parameter.hint.is_some() {
                        self.hinted_hook_value(class, property, hook.name.value)
                    } else {
                        self.hook_value(class, property)
                    };
                    collected.declare(Root::Variable(parameter.variable.name), taint);
                    collected.escape(Root::Variable(parameter.variable.name));
                }
            }
            None if hook.name.value.eq_ignore_ascii_case(SET) => {
                collected.declare(Root::Variable(VALUE), self.hook_value(class, property));
                collected.escape(Root::Variable(VALUE));
            }
            None => {}
        }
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
        collected.close(closure.span(), parameter_roots(&closure.parameter_list));
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        let metadata = self.closure(arrow.span());
        let untyped = collected.untyped(arrow.span());
        declare_parameters(&arrow.parameter_list, metadata, untyped, collected);
        collected.close(arrow.span(), parameter_roots(&arrow.parameter_list));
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
                    collected.escape(Root::Variable(direct.name));
                }
                Variable::Indirect(_) | Variable::Nested(_) => collected.overwrite_everything(),
            }
        }
    }

    fn walk_in_static(
        &self,
        statement: &'ast Static<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        for item in &statement.items {
            collected.escape(Root::Variable(item.variable().name));
        }
    }

    fn walk_in_direct_variable(
        &self,
        variable: &'ast DirectVariable<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if variable.name != THIS {
            collected.occur(Root::Variable(variable.name), variable.span());
        }
    }

    fn walk_in_return(
        &self,
        statement: &'ast Return<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if let Some(value) = statement.value {
            let held = Self::holders(value, collected);
            collected.pass(held, When::Returned);
        }
    }

    fn walk_in_yield_value(
        &self,
        yielded: &'ast YieldValue<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.yields();
        if let Some(value) = yielded.value {
            let held = Self::holders(value, collected);
            collected.pass(held, When::Always);
        }
    }

    fn walk_in_yield_pair(
        &self,
        yielded: &'ast YieldPair<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.yields();
        let held = Self::holders(yielded.value, collected);
        collected.pass(held, When::Always);
    }

    fn walk_in_yield_from(
        &self,
        yielded: &'ast YieldFrom<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        collected.yields();
        let held = Self::holders(yielded.iterator, collected);
        collected.pass(held, When::Always);
    }

    fn walk_in_function_call(
        &self,
        call: &'ast FunctionCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if calls_native(call, EXTRACT) {
            collected.overwrite_everything();
        }
        self.bind_callbacks(Call::Function(call), None, &call.argument_list, collected);
        Self::write_through(Call::Function(call), &call.argument_list, collected);
        Self::pass_arguments(Call::Function(call), None, collected);
    }

    fn walk_in_method_call(
        &self,
        call: &'ast MethodCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        self.bind_callbacks(
            Call::Method(call),
            Some(call.object),
            &call.argument_list,
            collected,
        );
        Self::write_through(Call::Method(call), &call.argument_list, collected);
        Self::pass_arguments(Call::Method(call), Some(call.object), collected);
        Self::store_into(
            Call::Method(call),
            Some(call.object),
            &call.argument_list,
            collected,
        );
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        self.bind_callbacks(
            Call::NullSafe(call),
            Some(call.object),
            &call.argument_list,
            collected,
        );
        Self::write_through(Call::NullSafe(call), &call.argument_list, collected);
        Self::pass_arguments(Call::NullSafe(call), Some(call.object), collected);
        Self::store_into(
            Call::NullSafe(call),
            Some(call.object),
            &call.argument_list,
            collected,
        );
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        self.bind_callbacks(Call::Static(call), None, &call.argument_list, collected);
        Self::write_through(Call::Static(call), &call.argument_list, collected);
        Self::pass_arguments(Call::Static(call), None, collected);
        if matches!(
            call.class,
            Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_)
        ) {
            Self::store_into(Call::Static(call), None, &call.argument_list, collected);
        }
    }

    fn walk_in_instantiation(
        &self,
        instantiation: &'ast Instantiation<'arena>,
        collected: &mut Collected<'ast, 'arena>,
    ) {
        if let Some(list) = &instantiation.argument_list {
            Self::write_through(Call::New(instantiation), list, collected);
        }
        Self::pass_arguments(Call::New(instantiation), None, collected);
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
        let held = Self::holders(assignment.rhs, collected);
        if let Some((roots, overwrites)) = destructured(assignment.lhs) {
            if overwrites {
                collected.overwrite_everything();
            }
            collected.link(
                held,
                roots.iter().copied().map(Holder::Root).collect(),
                0,
                1,
            );
            collected.assign(Assigned {
                roots,
                levels: 0,
                source: Source::Destructured,
            });
            return;
        }
        let Some((target, levels)) = root(assignment.lhs) else {
            collected.pass(held, When::Always);
            return;
        };
        collected.link(held, vec![Holder::Root(target)], levels, 0);
        let simple = levels == 0 && matches!(assignment.operator, AssignmentOperator::Assign(_));
        let value = referenced(assignment.rhs).filter(|_| return simple);
        collected.assign(Assigned {
            roots: vec![target],
            levels,
            source: Source::Read(value.unwrap_or(assignment.rhs)),
        });
        if let Some((aliased, inside)) = value.and_then(root) {
            collected.link(
                Held {
                    value: assignment.lhs.span(),
                    holders: vec![(Holder::Root(target), Some(0))],
                },
                vec![Holder::Root(aliased)],
                inside,
                0,
            );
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
        let held = Self::holders(foreach.expression, collected);
        let element = foreach.target.value();
        if let Some((found, levels)) = root(referenced(element).unwrap_or(element)) {
            collected.link(held, vec![Holder::Root(found)], levels, 1);
        } else {
            let mut found = Vec::new();
            let mut overwrites = false;
            named(Node::Expression(element), &mut found, &mut overwrites);
            collected.link(held, found.into_iter().map(Holder::Root).collect(), 0, 2);
        }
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
    written: BTreeMap<Root<'arena>, Taint>,
    everything: bool,
}

impl<'arena> Roots<'arena> {
    fn of(&self, root: Root<'arena>) -> Taint {
        if self.everything && matches!(root, Root::Variable(_)) {
            return Taint::VALUE;
        }
        return self.taints.get(&root).copied().unwrap_or_default();
    }

    fn variable(&self, name: &[u8]) -> Taint {
        if self.everything {
            return Taint::VALUE;
        }
        return self
            .taints
            .iter()
            .find_map(|(root, taint)| {
                return matches!(root, Root::Variable(found) if *found == name).then_some(*taint);
            })
            .unwrap_or_default();
    }

    fn written_into(&self, holder: Holder<'arena>) -> Taint {
        if self.everything {
            return Taint::VALUE;
        }
        return self
            .written
            .iter()
            .filter(|(root, _)| return holder.names(**root))
            .map(|(_, taint)| return *taint)
            .max()
            .unwrap_or_default();
    }

    fn write(&mut self, root: Root<'arena>, taint: Taint) -> bool {
        let current = self.written.entry(root).or_default();
        if taint > *current {
            *current = taint;
        }
        return self.raise(root, taint);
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
    owners: Vec<(Span, Word)>,
    scopes: Vec<(Span, Roots<'arena>)>,
    containers: RefCell<HashMap<Word, bool>>,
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
            properties: Vec::new(),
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
            containers: RefCell::new(HashMap::new()),
        };
        let settled = collected
            .scopes
            .iter()
            .map(|scope| {
                return (
                    scope.span,
                    lookups.settle(scope, &collected.scopes, Taint::CLEAN, &[]),
                );
            })
            .collect();
        lookups.scopes = settled;
        return lookups;
    }

    fn settle<'ast>(
        &self,
        scope: &Scope<'ast, 'arena>,
        all: &[Scope<'ast, 'arena>],
        fed: Taint,
        within: &[Span],
    ) -> Roots<'arena> {
        let mut roots = Roots {
            taints: BTreeMap::new(),
            written: BTreeMap::new(),
            everything: scope.everything,
        };
        for &(root, taint) in &scope.declared {
            roots.raise(root, taint.max(fed));
        }
        roots.raise(Root::Variable(THIS), fed);
        let (invoked, stored): (Vec<&Bound<'ast, 'arena>>, Vec<&Bound<'ast, 'arena>>) = scope
            .bound
            .iter()
            .partition(|bound| return self.invokes_with_inputs(bound.call, bound.slot));
        for bound in stored {
            for &(root, hint) in &bound.parameters {
                if hint == Hint::Untyped {
                    roots.raise(root, Taint::VALUE);
                }
            }
        }
        let holders: Vec<Vec<bool>> = invoked
            .iter()
            .map(|bound| {
                return (0..bound.parameters.len())
                    .map(|index| return self.hands_holder(bound.call, bound.slot, index))
                    .collect();
            })
            .collect();
        let mut sharing = self.sharing(scope, &invoked);
        loop {
            let mut changed = false;
            for assignment in &scope.assigned {
                let taint = match assignment.source {
                    Source::Destructured => Taint::VALUE,
                    Source::Read(source) => self.taint(Node::Expression(source), &roots),
                    Source::Element(source) => self.taint(Node::Expression(source), &roots).read(),
                    Source::Written(call, slot) => self.written(call, slot, &roots, all, within),
                    Source::Stored(call) => self.stored(call, &roots),
                }
                .deeper(assignment.levels);
                let inside =
                    assignment.levels > 0 || matches!(assignment.source, Source::Stored(_));
                for &root in &assignment.roots {
                    changed |= if inside {
                        roots.write(root, taint)
                    } else {
                        roots.raise(root, taint)
                    };
                }
            }
            for (bound, holders) in invoked.iter().zip(&holders) {
                let fed = bound
                    .inputs
                    .iter()
                    .map(|input| return self.taint(Node::Expression(input), &roots))
                    .max()
                    .unwrap_or_default();
                if fed == Taint::CLEAN {
                    continue;
                }
                for (&(root, hint), &holder) in bound.parameters.iter().zip(holders) {
                    let taint = match hint {
                        Hint::NonNull => fed.read().non_null(),
                        Hint::Untyped | Hint::Declared if holder => fed.non_null(),
                        Hint::Untyped | Hint::Declared => fed.read(),
                    };
                    changed |= roots.raise(root, taint);
                }
            }
            changed |= self.share(&mut sharing, scope, &mut roots);
            if !changed {
                return roots;
            }
        }
    }

    fn sharing<'s>(
        &self,
        scope: &'s Scope<'_, 'arena>,
        invoked: &[&'s Bound<'_, 'arena>],
    ) -> Sharing<'s, 'arena> {
        let mut escaped = Escaped {
            roots: [Root::Variable(THIS), Root::Static]
                .into_iter()
                .chain(scope.escaped.iter().copied())
                .map(|root| return (root, 0))
                .collect(),
            compacted: BTreeSet::new(),
            everything: scope.exposed,
        };
        let mut deferred = scope.generator;
        for (span, parameters) in &scope.closures {
            if !invoked.iter().any(|bound| return bound.span == *span) {
                deferred = true;
                for &parameter in parameters {
                    escaped.expose(Holder::Root(parameter), 0);
                }
            }
        }
        let mut floors: BTreeMap<Root<'arena>, u8> = BTreeMap::new();
        for &(root, span) in &scope.occurrences {
            if let Some(depth) = self
                .artifacts
                .get_expression_type(&span)
                .and_then(|typed| return self.collection_depth(typed))
            {
                let floor = floors.entry(root).or_insert(depth);
                *floor = (*floor).min(depth);
            }
        }
        let mut handed = Vec::new();
        for bound in invoked {
            let parameters: Vec<Holder<'arena>> = bound
                .parameters
                .iter()
                .map(|&(root, _)| return Holder::Root(root))
                .collect();
            for held in &bound.held {
                handed.push((parameters.clone(), held));
            }
        }
        return Sharing {
            escaped,
            deferred,
            floors,
            handed,
        };
    }

    fn share(
        &self,
        sharing: &mut Sharing<'_, 'arena>,
        scope: &Scope<'_, 'arena>,
        roots: &mut Roots<'arena>,
    ) -> bool {
        let mut changed = false;
        for escape in &scope.escapes {
            let holders = self.live(&escape.held);
            if !holders.is_empty() && self.escapes(escape.when, sharing.deferred, roots) {
                for &(holder, levels) in holders {
                    changed |= sharing.escaped.expose(holder, levels.unwrap_or(0));
                }
            }
        }
        let handed = std::mem::take(&mut sharing.handed);
        for (parameters, held) in &handed {
            let element = self
                .live(held)
                .iter()
                .filter_map(|&(holder, levels)| {
                    let depth = sharing.escaped.depth(holder)?;
                    return Some(levels.map_or(0, |levels| {
                        return depth.saturating_sub(levels.saturating_add(1));
                    }));
                })
                .min();
            if let Some(element) = element {
                for &parameter in parameters {
                    changed |= sharing.escaped.expose(parameter, element);
                }
            }
            changed |= self.carry(sharing, held, parameters, 0, 1, roots);
        }
        sharing.handed = handed;
        for link in &scope.links {
            changed |= self.carry(
                sharing,
                &link.held,
                &link.from,
                link.read,
                link.inside,
                roots,
            );
        }
        for (&root, &floor) in &sharing.floors {
            if let Some(depth) = sharing.escaped.depth(Holder::Root(root)) {
                changed |= roots.write(root, Taint::at(floor.max(depth.saturating_add(1))));
            }
        }
        return changed;
    }

    fn carry(
        &self,
        sharing: &mut Sharing<'_, 'arena>,
        held: &Held<'arena>,
        from: &[Holder<'arena>],
        read: u8,
        inside: u8,
        roots: &mut Roots<'arena>,
    ) -> bool {
        let holders = self.live(held);
        if holders.is_empty() {
            return false;
        }
        let mut changed = false;
        if let Some(depth) = sharing.escaped.shallowest(from) {
            for &(holder, levels) in holders {
                let shared = levels.map_or(0, |levels| {
                    return levels
                        .saturating_add(inside)
                        .saturating_add(depth.saturating_sub(read));
                });
                changed |= sharing.escaped.expose(holder, shared);
            }
        }
        let slot = from
            .iter()
            .map(|&from| return roots.written_into(from).read_levels(read))
            .max()
            .unwrap_or_default();
        if slot == Taint::CLEAN {
            return changed;
        }
        for &(holder, levels) in holders {
            match (holder, levels) {
                (Holder::Root(root), Some(levels)) => {
                    let element = slot.non_null().deeper(inside.saturating_add(levels));
                    changed |= roots.write(root, element);
                }
                _ => {
                    for (&root, &floor) in &sharing.floors {
                        if holder.names(root) {
                            changed |= roots.write(root, Taint::at(floor));
                        }
                    }
                }
            }
        }
        return changed;
    }

    fn live<'h>(&self, held: &'h Held<'arena>) -> &'h [(Holder<'arena>, Option<u8>)] {
        if self
            .artifacts
            .get_expression_type(&held.value)
            .is_some_and(|typed| return inert(self.metadata, typed))
        {
            return &[];
        }
        return &held.holders;
    }

    fn escapes(&self, when: When<'_, 'arena>, deferred: bool, roots: &Roots<'arena>) -> bool {
        return match when {
            When::Always => true,
            When::Returned => deferred,
            When::Passed(call) => self.passes_out(call, roots),
            When::Received(call, rooted) => self.receives_out(call, rooted, roots),
        };
    }

    fn targets(&self, call: Call<'_, 'arena>) -> Option<Vec<&FunctionLikeMetadata>> {
        return match call {
            Call::Function(function) => {
                let found = self.named_function(function.function);
                (!found.is_empty()).then_some(found)
            }
            Call::New(instantiation) => self.classes_of(instantiation.class).map(|classes| {
                return classes
                    .iter()
                    .filter_map(|class| {
                        return self.metadata.get_declaring_method(class, CONSTRUCTOR);
                    })
                    .collect();
            }),
            Call::Method(_) | Call::NullSafe(_) | Call::Static(_) => {
                let (classes, method) = self.receivers(call)?;
                if classes.is_empty() {
                    return None;
                }
                classes
                    .iter()
                    .flat_map(|class| {
                        return std::iter::once(word(class))
                            .chain(self.metadata.get_all_descendants(class));
                    })
                    .map(|receiver| {
                        return self
                            .metadata
                            .get_declaring_method(receiver.as_bytes(), method);
                    })
                    .collect()
            }
        };
    }

    fn hands_holder(&self, call: Call<'_, 'arena>, slot: Slot<'arena>, index: usize) -> bool {
        return self.targets(call).is_some_and(|callees| {
            return !callees.is_empty()
                && callees.iter().all(|callee| {
                    return slot
                        .parameter(callee)
                        .is_some_and(|parameter| return passes_holder(parameter, index));
                });
        });
    }

    fn hands_callable(call: Call<'_, 'arena>, callees: &[&FunctionLikeMetadata]) -> bool {
        return call.arguments().is_some_and(|list| {
            return slotted(list).any(|(slot, value)| {
                return !matches!(
                    value.unparenthesized(),
                    Expression::Closure(_) | Expression::ArrowFunction(_)
                ) && callees
                    .iter()
                    .any(|callee| return slot.parameter(callee).is_some_and(invokable));
            });
        });
    }

    fn passes_out(&self, call: Call<'_, 'arena>, roots: &Roots<'arena>) -> bool {
        let Some(callees) = self.targets(call) else {
            return true;
        };
        if callees.iter().all(|callee| return mutation_free(callee)) {
            return false;
        }
        if callees.iter().any(|callee| return self.ours(callee.span)) {
            return true;
        }
        let (inputs, _) = self.invoked(call, roots);
        return inputs != Taint::CLEAN || Self::hands_callable(call, &callees);
    }

    fn receives_out(&self, call: Call<'_, 'arena>, rooted: bool, roots: &Roots<'arena>) -> bool {
        let Some(callees) = self.targets(call) else {
            return true;
        };
        if callees.iter().all(|callee| return mutation_free(callee)) {
            return false;
        }
        if callees.iter().any(|callee| return self.ours(callee.span)) {
            return true;
        }
        return Self::hands_callable(call, &callees)
            || (!rooted && self.stored(call, roots) != Taint::CLEAN);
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

    fn container(&self, class: Word) -> bool {
        if let Some(&known) = self.containers.borrow().get(&class) {
            return known;
        }
        let found = container(self.metadata, class.as_bytes());
        self.containers.borrow_mut().insert(class, found);
        return found;
    }

    fn collection_depth(&self, union: &TUnion) -> Option<u8> {
        return union
            .types
            .iter()
            .filter_map(|atomic| {
                return match atomic {
                    TAtomic::Object(TObject::Named(named))
                        if type_arguments(named).is_some() && self.container(named.name) =>
                    {
                        Some(1)
                    }
                    TAtomic::Array(array) => array_values(array)
                        .into_iter()
                        .filter_map(|value| return self.collection_depth(value))
                        .min()
                        .map(|depth| return depth.saturating_add(1)),
                    _ => None,
                };
            })
            .min();
    }

    fn self_typed(&self, expression: &Expression<'arena>) -> Taint {
        let fixed = self
            .artifacts
            .get_expression_type(expression)
            .is_some_and(|typed| {
                return typed.types.iter().any(|atomic| {
                    return matches!(
                        atomic,
                        TAtomic::Object(TObject::Named(named))
                            if type_arguments(named).is_none_or(|arguments| {
                                return arguments.iter().any(TUnion::has_template_types);
                            }) && self.container(named.name)
                    );
                });
            });
        if fixed {
            return Taint::INSIDE;
        }
        return Taint::CLEAN;
    }

    fn taint(&self, node: Node<'_, 'arena>, roots: &Roots<'arena>) -> Taint {
        return match node {
            Node::Expression(expression) => {
                let found = self.children(node, roots);
                if found == Taint::VALUE {
                    return found;
                }
                found.max(self.self_typed(expression))
            }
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
            Node::FunctionCall(call) => self.call(Call::Function(call), roots),
            Node::MethodCall(call) => self.call(Call::Method(call), roots),
            Node::NullSafeMethodCall(call) => self.call(Call::NullSafe(call), roots),
            Node::StaticMethodCall(call) => self.call(Call::Static(call), roots),
            Node::PartialApplication(partial) => self
                .called(Taint::VALUE, &self.applied(partial))
                .contained(),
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

    fn methods(
        &self,
        classes: Option<Vec<&[u8]>>,
        method: &ClassLikeMemberSelector<'arena>,
    ) -> Vec<&FunctionLikeMetadata> {
        let (ClassLikeMemberSelector::Identifier(method), Some(classes)) = (method, classes) else {
            return Vec::new();
        };
        return classes
            .iter()
            .filter_map(|class| return self.metadata.get_declaring_method(class, method.value))
            .collect();
    }

    fn named_function(&self, function: &Expression<'arena>) -> Vec<&FunctionLikeMetadata> {
        return match function {
            Expression::Identifier(identifier) => self.function(identifier).into_iter().collect(),
            _ => Vec::new(),
        };
    }

    fn invoked(
        &self,
        call: Call<'_, 'arena>,
        roots: &Roots<'arena>,
    ) -> (Taint, Vec<&FunctionLikeMetadata>) {
        return match call {
            Call::Function(call) => (
                self.inputs(None, &call.argument_list, roots),
                self.named_function(call.function),
            ),
            Call::Method(call) => (
                self.inputs(Some(call.object), &call.argument_list, roots),
                self.methods(self.objects(call.object), &call.method),
            ),
            Call::NullSafe(call) => (
                self.inputs(Some(call.object), &call.argument_list, roots),
                self.methods(self.objects(call.object), &call.method),
            ),
            Call::Static(call) => (
                self.inputs(None, &call.argument_list, roots)
                    .max(self.class_expression(call.class, roots)),
                self.methods(self.classes_of(call.class), &call.method),
            ),
            Call::New(instantiation) => (
                instantiation
                    .argument_list
                    .as_ref()
                    .map_or(Taint::CLEAN, |list| return self.inputs(None, list, roots))
                    .max(self.class_expression(instantiation.class, roots)),
                self.classes_of(instantiation.class)
                    .unwrap_or_default()
                    .iter()
                    .filter_map(|class| {
                        return self.metadata.get_declaring_method(class, CONSTRUCTOR);
                    })
                    .collect(),
            ),
        };
    }

    fn receivers(&self, call: Call<'_, 'arena>) -> Option<(Vec<&[u8]>, &'arena [u8])> {
        let (classes, method) = match call {
            Call::Method(call) => (self.objects(call.object), &call.method),
            Call::NullSafe(call) => (self.objects(call.object), &call.method),
            Call::Static(call) => (self.classes_of(call.class), &call.method),
            Call::Function(_) | Call::New(_) => return None,
        };
        let ClassLikeMemberSelector::Identifier(method) = method else {
            return None;
        };
        return classes.map(|classes| return (classes, method.value));
    }

    fn invokes_with_inputs(&self, call: Call<'_, 'arena>, slot: Slot<'arena>) -> bool {
        let calls_back = |callee: &FunctionLikeMetadata| {
            return !self.ours(callee.span) && slot.parameter(callee).is_some_and(invokable);
        };
        if let Call::Function(function) = call {
            let callees = self.named_function(function.function);
            return !callees.is_empty()
                && callees.iter().all(|callee| {
                    return calls_back(callee)
                        && INVOKING_FUNCTIONS.iter().any(|name| {
                            return callee.name.as_bytes().eq_ignore_ascii_case(name);
                        });
                });
        }
        let Some((classes, method)) = self.receivers(call) else {
            return false;
        };
        return !classes.is_empty()
            && classes.iter().all(|class| {
                return std::iter::once(word(class))
                    .chain(self.metadata.get_all_descendants(class))
                    .all(|receiver| {
                        let receiver = receiver.as_bytes();
                        return self
                            .metadata
                            .get_declaring_method_class(receiver, method)
                            .is_some_and(|declaring| {
                                return INVOKING_CLASSES.iter().any(|invoking| {
                                    return declaring.as_bytes().eq_ignore_ascii_case(invoking);
                                });
                            })
                            && self
                                .metadata
                                .get_declaring_method(receiver, method)
                                .is_some_and(calls_back);
                    });
            });
    }

    fn applied(&self, partial: &PartialApplication<'arena>) -> Vec<&FunctionLikeMetadata> {
        return match partial {
            PartialApplication::Function(partial) => self.named_function(partial.function),
            PartialApplication::Method(partial) => {
                self.methods(self.objects(partial.object), &partial.method)
            }
            PartialApplication::StaticMethod(partial) => {
                self.methods(self.classes_of(partial.class), &partial.method)
            }
        };
    }

    fn call(&self, call: Call<'_, 'arena>, roots: &Roots<'arena>) -> Taint {
        let (inputs, callees) = self.invoked(call, roots);
        if matches!(call, Call::Function(_))
            && callees.iter().any(|callee| return unserializes(callee))
        {
            return Taint::VALUE;
        }
        return self.called(inputs, &callees);
    }

    fn written<'ast>(
        &self,
        call: Call<'ast, 'arena>,
        slot: Slot<'arena>,
        roots: &Roots<'arena>,
        all: &[Scope<'ast, 'arena>],
        within: &[Span],
    ) -> Taint {
        let (inputs, callees) = self.invoked(call, roots);
        if callees.is_empty() {
            return Taint::VALUE;
        }
        return callees
            .iter()
            .filter_map(|callee| {
                return slot
                    .parameter(callee)
                    .filter(|parameter| return parameter.flags.is_by_reference())
                    .map(|parameter| return (callee, parameter));
            })
            .map(|(callee, parameter)| {
                if self.ours(callee.span) {
                    return self.left_in(callee, parameter, inputs, all, within);
                }
                if inputs == Taint::CLEAN {
                    return Taint::CLEAN;
                }
                return Taint::VALUE;
            })
            .max()
            .unwrap_or_default();
    }

    fn keeps_arguments_out(&self, call: Call<'_, 'arena>) -> bool {
        let Some((classes, method)) = self.receivers(call) else {
            return false;
        };
        return !classes.is_empty()
            && classes.iter().all(|class| {
                return std::iter::once(word(class))
                    .chain(self.metadata.get_all_descendants(class))
                    .all(|receiver| {
                        return self
                            .metadata
                            .get_declaring_method(receiver.as_bytes(), method)
                            .is_some_and(mutation_free);
                    });
            });
    }

    fn stored(&self, call: Call<'_, 'arena>, roots: &Roots<'arena>) -> Taint {
        let (Call::Method(_) | Call::NullSafe(_) | Call::Static(_)) = call else {
            return Taint::CLEAN;
        };
        let Some(list) = call.arguments() else {
            return Taint::CLEAN;
        };
        if self.keeps_arguments_out(call) {
            return Taint::CLEAN;
        }
        let callees = self.targets(call).unwrap_or_default();
        return slotted(list)
            .map(|(slot, value)| {
                let taint = self.expression(value, roots);
                if callees
                    .iter()
                    .any(|callee| return slot.parameter(callee).is_some_and(keeps_results))
                {
                    return taint;
                }
                return taint.contained();
            })
            .max()
            .unwrap_or_default();
    }

    fn dispatched_exactly(&self, callee: &FunctionLikeMetadata) -> bool {
        let Some(method) = callee.method_metadata.as_ref() else {
            return true;
        };
        return method.is_final
            || method.visibility.is_private()
            || self
                .owner(callee.span)
                .and_then(|owner| return self.metadata.get_class_like(owner))
                .is_some_and(|owner| return owner.flags.is_final());
    }

    fn left_in<'ast>(
        &self,
        callee: &FunctionLikeMetadata,
        parameter: &FunctionLikeParameterMetadata,
        inputs: Taint,
        all: &[Scope<'ast, 'arena>],
        within: &[Span],
    ) -> Taint {
        if within.contains(&callee.span) || !self.dispatched_exactly(callee) {
            return Taint::VALUE;
        }
        let Some(scope) = all.iter().find(|scope| return scope.span == callee.span) else {
            return Taint::VALUE;
        };
        let mut deeper = Vec::with_capacity(within.len().saturating_add(1));
        deeper.extend_from_slice(within);
        deeper.push(callee.span);
        return self
            .settle(scope, all, inputs, &deeper)
            .variable(parameter.get_name().0.as_bytes());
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
        let carried = callees
            .iter()
            .map(|callee| return carried(callee, self.ours(callee.span), inputs))
            .max()
            .unwrap_or(Taint::VALUE);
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
            .map(|(_, name)| return name.as_bytes());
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
            return found
                .type_metadata
                .as_ref()
                .and_then(|typed| return self.collection_depth(&typed.type_union))
                .map_or(Taint::CLEAN, Taint::at);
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
        let held = self.children(Node::Expression(object), roots).read();
        let ClassLikeMemberSelector::Identifier(name) = property else {
            return Taint::VALUE;
        };
        let mut variable = Vec::with_capacity(name.value.len().saturating_add(1));
        variable.push(b'$');
        variable.extend_from_slice(name.value);
        let Some(classes) = self.objects(object) else {
            return Taint::VALUE;
        };
        let declared = classes
            .iter()
            .map(|class| return self.declared_property(class, &variable))
            .max()
            .unwrap_or_default();
        let templated = classes.iter().any(|class| {
            return self
                .metadata
                .get_declaring_property(class, &variable)
                .and_then(|found| return found.type_metadata.as_ref())
                .is_some_and(|typed| return typed.type_union.has_template_types());
        });
        let resolved = if templated {
            self.self_typed(object)
        } else {
            Taint::CLEAN
        };
        return held.max(declared).max(resolved);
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
