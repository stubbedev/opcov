use std::collections::btree_map::Entry;
use std::collections::{BTreeMap, BTreeSet};
use std::mem;

use mago_span::HasSpan;
use mago_syntax::comments::docblock::get_docblock_before_position;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrowFunction, Assignment, AssignmentOperator,
    AttributeList, Binary, BinaryOperator, Break, Call, Class, ClassLikeConstant,
    ClassLikeConstantSelector, ClassLikeMember, ClassLikeMemberSelector, Closure, Conditional,
    Constant, Construct as LanguageConstruct, Continue, DirectVariable, DoWhile, Enum, EnumCase,
    EnumCaseItem, Expression, For, Foreach, ForeachTarget, Function, FunctionCall,
    FunctionLikeParameter, FunctionLikeParameterDefaultValue, Global, Goto, Hint, HookedProperty,
    If, IfBody, IndirectVariable, Interface, IssetConstruct, Literal, Match, MatchArm, Method,
    NamedArgument, Namespace, NestedVariable, NullSafeMethodCall, NullSafePropertyAccess,
    PlainProperty, PositionalArgument, Program, PropertyConcreteItem, PropertyHook, PropertyItem,
    Return, Sequence, Statement, StaticItem, Switch, SwitchBody, SwitchCase, Trait, Trivia, Try,
    UnaryPostfix, UnaryPrefix, UnaryPrefixOperator, Unset, Use, UseItems, UseType, Variable, While,
};
use mago_syntax::walker::{
    MutWalker, walk_attribute_list_mut, walk_class_like_constant_mut, walk_constant_mut,
    walk_enum_case_mut, walk_function_like_parameter_default_value_mut,
    walk_property_concrete_item_mut,
};
use opcov_core::encoding;
use opcov_core::kind::LoopKind;

use super::bindings::{Bindings, Declared};
use super::construct::{
    BodyPos, BranchKind, Clause, Detail, EnumCases, NonEmpty, Shape, SwitchSubject,
};
use super::doc;
use super::marker::{RawMarker, markers};
use super::matching::{ConstructId, Site, SiteClass};
use super::names::{ClassName, Names, identifier_bytes};
use super::position::ByteSpan;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum RawClass {
    Named(Vec<u8>),
    Anonymous(ByteSpan),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum RawDeclaration {
    Main,
    Function {
        name: Vec<u8>,
    },
    Method {
        class: Option<RawClass>,
        method: Vec<u8>,
        at: u32,
    },
    Hook {
        class: Option<RawClass>,
        property: Option<Vec<u8>>,
        hook: Vec<u8>,
        at: u32,
    },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum RawClosure {
    Braced { start: u32, end: u32 },
    Arrow { start: u32, body_end: u32 },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Placement {
    pub(super) order: u32,
    pub(super) root: RawDeclaration,
    pub(super) deferred: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum RawKey {
    Declaration(RawDeclaration),
    Closure {
        closure: RawClosure,
        placement: Placement,
    },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct RawConstruct {
    pub(super) span: ByteSpan,
    pub(super) shape: Shape<ByteSpan>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Nesting {
    Root,
    Nested,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum SubjectType {
    Class(ClassName),
    Property { class: ClassName, name: Box<[u8]> },
}

#[derive(Debug)]
enum Subject {
    Typed(SubjectType),
    Variable { name: Vec<u8>, at: u32 },
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct EnumSubject<T> {
    construct: usize,
    subject: T,
    arms: EnumCases,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
enum Callee {
    Function(Box<[u8]>),
    Method(ClassName, Box<[u8]>),
}

impl Callee {
    fn method(class: ClassName, name: &[u8]) -> Self {
        return Self::Method(class, name.to_ascii_lowercase().into_boxed_slice());
    }
}

#[derive(Debug)]
enum Iterated {
    Variable { name: Vec<u8>, at: u32 },
    Call(Callee),
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Documented {
    callee: String,
    declared: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct RawFunction {
    pub(super) key: RawKey,
    pub(super) span: ByteSpan,
    pub(super) constructs: Vec<RawConstruct>,
    pub(super) sites: Vec<Site<ByteSpan, ByteSpan>>,
    enum_subjects: Vec<EnumSubject<SubjectType>>,
    iterated_calls: Vec<(usize, Callee)>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Collected {
    pub(super) functions: Vec<RawFunction>,
    pub(super) anonymous_classes: Vec<ByteSpan>,
    pub(super) enums: Vec<EnumCases>,
    pub(super) markers: Vec<RawMarker>,
}

fn acknowledge(constructs: &mut [RawConstruct], index: usize, reason: NonEmpty) {
    if let Some(RawConstruct {
        shape: Shape::Loop { non_empty, .. },
        ..
    }) = constructs.get_mut(index)
    {
        *non_empty = Some(reason);
    }
}

fn text(bytes: &[u8]) -> String {
    return encoding::encode(bytes).into_owned();
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum ClassKind {
    Enum,
    Other,
}

#[derive(Debug, Clone)]
struct ClassContext {
    name: ClassName,
    kind: ClassKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Unwind {
    Loop,
    Finally(ConstructId<ByteSpan>),
}

#[derive(Debug)]
struct Scope {
    function: RawFunction,
    root: RawDeclaration,
    deferred: bool,
    unwind: Vec<Unwind>,
    constant: bool,
    this: Option<ClassContext>,
    bindings: Bindings,
    parameter_docs: Vec<(Vec<u8>, String)>,
    enum_subjects: Vec<EnumSubject<Subject>>,
    iterated: Vec<(usize, Iterated)>,
}

impl Scope {
    fn new(key: RawKey, span: ByteSpan, root: RawDeclaration, deferred: bool) -> Self {
        return Self {
            function: RawFunction {
                key,
                span,
                constructs: Vec::new(),
                sites: Vec::new(),
                enum_subjects: Vec::new(),
                iterated_calls: Vec::new(),
            },
            root,
            deferred,
            unwind: Vec::new(),
            constant: false,
            this: None,
            bindings: Bindings::default(),
            parameter_docs: Vec::new(),
            enum_subjects: Vec::new(),
            iterated: Vec::new(),
        };
    }

    fn finish(self) -> RawFunction {
        let Self {
            mut function,
            bindings,
            enum_subjects,
            iterated,
            ..
        } = self;
        for (construct, iterated) in iterated {
            match iterated {
                Iterated::Call(callee) => function.iterated_calls.push((construct, callee)),
                Iterated::Variable { name, at } => {
                    if let Some(Declared::NonEmpty(declared)) = bindings.declared(&name, at) {
                        let reason = NonEmpty::Variable {
                            name: text(&name),
                            declared: declared.clone(),
                        };
                        acknowledge(&mut function.constructs, construct, reason);
                    }
                }
            }
        }
        function.enum_subjects = enum_subjects
            .into_iter()
            .filter_map(|pending| {
                let subject = match pending.subject {
                    Subject::Typed(typed) => typed,
                    Subject::Variable { name, at } => match bindings.declared(&name, at)? {
                        Declared::Class(class) => SubjectType::Class(class.clone()),
                        Declared::NonEmpty(_) => return None,
                    },
                };
                return Some(EnumSubject {
                    construct: pending.construct,
                    subject,
                    arms: pending.arms,
                });
            })
            .collect();
        return function;
    }
}

#[derive(Debug)]
struct Collector<'t> {
    trivia: &'t [Trivia<'t>],
    names: Names,
    classes: Vec<RawClass>,
    contexts: Vec<Option<ClassContext>>,
    properties: Vec<Vec<u8>>,
    property_types: BTreeMap<(ClassName, Box<[u8]>), Option<ClassName>>,
    enums: Vec<EnumCases>,
    returns: BTreeMap<Callee, Option<Documented>>,
    current: Scope,
    parents: Vec<Scope>,
    finished: Vec<RawFunction>,
    anonymous_classes: Vec<ByteSpan>,
    closures: u32,
    enclosing_statements: u32,
}

pub(super) fn collect(program: &Program<'_>, length: u32) -> Collected {
    let mut collector = Collector {
        trivia: program.trivia.as_slice(),
        names: Names::default(),
        classes: Vec::new(),
        contexts: Vec::new(),
        properties: Vec::new(),
        property_types: BTreeMap::new(),
        enums: Vec::new(),
        returns: BTreeMap::new(),
        current: Scope::new(
            RawKey::Declaration(RawDeclaration::Main),
            ByteSpan::new(0, length),
            RawDeclaration::Main,
            false,
        ),
        parents: Vec::new(),
        finished: Vec::new(),
        anonymous_classes: Vec::new(),
        closures: 0,
        enclosing_statements: 0,
    };
    collector.walk_program(program, &mut ());
    let Collector {
        property_types,
        enums,
        returns,
        current,
        mut finished,
        anonymous_classes,
        ..
    } = collector;
    finished.push(current.finish());
    for function in &mut finished {
        for pending in mem::take(&mut function.enum_subjects) {
            let class = match pending.subject {
                SubjectType::Class(class) => Some(class),
                SubjectType::Property { class, name } => {
                    property_types.get(&(class, name)).cloned().flatten()
                }
            };
            if class.as_ref() != Some(pending.arms.name()) {
                continue;
            }
            if let Some(RawConstruct {
                shape: Shape::Match { covers, .. },
                ..
            }) = function.constructs.get_mut(pending.construct)
            {
                *covers = Some(pending.arms);
            }
        }
        for (construct, callee) in mem::take(&mut function.iterated_calls) {
            if let Some(Some(documented)) = returns.get(&callee) {
                let reason = NonEmpty::Returns {
                    callee: documented.callee.clone(),
                    declared: documented.declared.clone(),
                };
                acknowledge(&mut function.constructs, construct, reason);
            }
        }
    }
    return Collected {
        functions: finished,
        anonymous_classes,
        enums,
        markers: markers(program.trivia.as_slice()),
    };
}

#[derive(Debug, Default)]
struct Variables(Vec<(Vec<u8>, u32)>);

impl<'ast, 'arena> MutWalker<'ast, 'arena, ()> for Variables {
    fn walk_in_direct_variable(&mut self, variable: &'ast DirectVariable<'arena>, (): &mut ()) {
        self.0
            .push((variable_name(variable.name), variable.span.start.offset));
    }
}

fn assigned_variable(statement: &Statement<'_>) -> Option<Vec<u8>> {
    let Statement::Expression(statement) = statement else {
        return None;
    };
    let Expression::Assignment(assignment) = statement.expression else {
        return None;
    };
    let Expression::Variable(Variable::Direct(variable)) = assignment.lhs else {
        return None;
    };
    return Some(variable_name(variable.name));
}

fn is_this(expression: &Expression<'_>) -> bool {
    return matches!(
        expression,
        Expression::Variable(Variable::Direct(variable)) if variable.name == b"$this"
    );
}

fn variable_name(name: &[u8]) -> Vec<u8> {
    return name.strip_prefix(b"$").unwrap_or(name).to_vec();
}

const fn property_name<'a>(item: &PropertyItem<'a>) -> &'a [u8] {
    return match item {
        PropertyItem::Abstract(item) => item.variable.name,
        PropertyItem::Concrete(item) => item.variable.name,
    };
}

const fn switch_subject(expression: &Expression<'_>) -> SwitchSubject {
    return match expression {
        Expression::Parenthesized(inner) => switch_subject(inner.expression),
        Expression::Literal(Literal::True(_)) => SwitchSubject::True,
        Expression::Literal(Literal::False(_)) => SwitchSubject::False,
        _ => SwitchSubject::Other,
    };
}

fn is_executable(statement: &Statement<'_>) -> bool {
    return match statement {
        Statement::Noop(_)
        | Statement::Label(_)
        | Statement::OpeningTag(_)
        | Statement::ClosingTag(_) => false,
        Statement::Block(block) => block.statements.iter().any(is_executable),
        _ => true,
    };
}

const fn switch_cases<'ast, 'arena>(body: &'ast SwitchBody<'arena>) -> &'ast [SwitchCase<'arena>] {
    return match body {
        SwitchBody::BraceDelimited(body) => body.cases.nodes,
        SwitchBody::ColonDelimited(body) => body.cases.nodes,
    };
}

const fn case_statements<'ast, 'arena>(
    case: &'ast SwitchCase<'arena>,
) -> &'ast Sequence<'arena, Statement<'arena>> {
    return match case {
        SwitchCase::Expression(case) => &case.statements,
        SwitchCase::Default(case) => &case.statements,
    };
}

fn clause_shapes(cases: &[SwitchCase<'_>]) -> Vec<Clause<ByteSpan>> {
    let mut next = BodyPos::End;
    let mut clauses: Vec<Clause<ByteSpan>> = cases
        .iter()
        .enumerate()
        .rev()
        .map(|(index, case)| {
            if case_statements(case).iter().any(is_executable) {
                next = BodyPos::Clause(index);
            }
            return Clause {
                span: ByteSpan::of(case.span()),
                is_default: matches!(case, SwitchCase::Default(_)),
                body: next,
            };
        })
        .collect();
    clauses.reverse();
    return clauses;
}

fn catch_types(hint: &Hint<'_>, types: &mut Vec<ByteSpan>) {
    if let Hint::Union(union) = hint {
        catch_types(union.left, types);
        catch_types(union.right, types);
        return;
    }
    types.push(ByteSpan::of(hint.span()));
}

const fn loop_levels(level: Option<&Expression<'_>>) -> Option<u64> {
    let Some(level) = level else {
        return Some(1);
    };
    return match level {
        Expression::Literal(Literal::Integer(integer)) => integer.value,
        _ => None,
    };
}

fn last_argument<'ast, 'arena>(
    arguments: &'ast ArgumentList<'arena>,
) -> Option<&'ast Expression<'arena>> {
    return arguments.arguments.last().map(Argument::value);
}

fn compiled_last<'ast, 'arena>(expression: &'ast Expression<'arena>) -> &'ast Expression<'arena> {
    let mut current = expression;
    loop {
        let next = match current {
            Expression::Binary(binary)
                if !matches!(binary.operator, BinaryOperator::Instanceof(_)) =>
            {
                Some(binary.rhs)
            }
            Expression::Parenthesized(inner) => Some(inner.expression),
            Expression::UnaryPrefix(unary) => Some(unary.operand),
            Expression::Assignment(assignment) if !is_destructuring(assignment.lhs) => {
                Some(assignment.rhs)
            }
            Expression::Conditional(conditional) => Some(conditional.r#else),
            Expression::Call(Call::Function(call)) => last_argument(&call.argument_list),
            Expression::Call(Call::Method(call)) => last_argument(&call.argument_list),
            Expression::Call(Call::NullSafeMethod(call)) => last_argument(&call.argument_list),
            Expression::Call(Call::StaticMethod(call)) => last_argument(&call.argument_list),
            Expression::Instantiation(instantiation) => {
                instantiation.argument_list.as_ref().and_then(last_argument)
            }
            _ => None,
        };
        let Some(next) = next else {
            return current;
        };
        current = next;
    }
}

const fn encloses(statement: &Statement<'_>) -> bool {
    return !matches!(
        statement,
        Statement::Namespace(_) | Statement::Block(_) | Statement::Function(_)
    );
}

const fn is_destructuring(expression: &Expression<'_>) -> bool {
    return matches!(
        expression,
        Expression::Array(_) | Expression::List(_) | Expression::LegacyArray(_)
    );
}

impl Collector<'_> {
    fn member_class(&self) -> Option<&ClassName> {
        return self.current.this.as_ref().map(|this| return &this.name);
    }

    fn lexical_class(&self) -> Option<&ClassName> {
        return self
            .contexts
            .last()
            .and_then(Option::as_ref)
            .map(|context| return &context.name);
    }

    fn hint_class(&self, hint: &Hint<'_>, own: Option<&ClassName>) -> Option<ClassName> {
        return match hint {
            Hint::Identifier(identifier) => Some(self.names.class(identifier)),
            Hint::Self_(_) | Hint::Static(_) => own.cloned(),
            Hint::Parenthesized(inner) => self.hint_class(inner.hint, own),
            _ => None,
        };
    }

    fn written_class(&self, name: &[u8]) -> Option<ClassName> {
        if name.eq_ignore_ascii_case(b"self") || name.eq_ignore_ascii_case(b"static") {
            return self.member_class().cloned();
        }
        return Some(self.names.written_class(name));
    }

    fn declared(&self, kind: &[u8]) -> Option<Declared> {
        if doc::non_empty(kind) {
            return Some(Declared::NonEmpty(text(kind)));
        }
        return doc::class_type(kind)
            .and_then(|name| return self.written_class(name))
            .map(Declared::Class);
    }

    fn annotate(&mut self, statement: &Statement<'_>) {
        let Some(docblock) =
            get_docblock_before_position(self.trivia, statement.span().start.offset)
        else {
            return;
        };
        let span = ByteSpan::of(statement.span());
        for typed in doc::tagged(docblock.value, b"var") {
            let Some(name) = typed
                .variable
                .map(<[u8]>::to_vec)
                .or_else(|| return assigned_variable(statement))
            else {
                continue;
            };
            if let Some(declared) = self.declared(typed.kind) {
                self.current.bindings.annotate(&name, declared, span);
            }
        }
    }

    fn write(&mut self, expression: &Expression<'_>) {
        let mut found = Variables::default();
        found.walk_expression(expression, &mut ());
        for (name, at) in found.0 {
            self.current.bindings.write(&name, at);
        }
    }

    fn write_variable(&mut self, variable: &DirectVariable<'_>) {
        self.current
            .bindings
            .write(&variable_name(variable.name), variable.span.start.offset);
    }

    fn property_type(&mut self, class: ClassName, name: &[u8], hint: Option<&Hint<'_>>) {
        let declared = hint.and_then(|hint| return self.hint_class(hint, Some(&class)));
        match self
            .property_types
            .entry((class, variable_name(name).into_boxed_slice()))
        {
            Entry::Vacant(entry) => {
                entry.insert(declared);
            }
            Entry::Occupied(mut entry) => {
                entry.insert(None);
            }
        }
    }

    fn enum_case(&self, expression: &Expression<'_>) -> Option<(ClassName, String)> {
        let Expression::Access(Access::ClassConstant(access)) = expression else {
            return None;
        };
        let ClassLikeConstantSelector::Identifier(case) = &access.constant else {
            return None;
        };
        let class = self.callee_class(access.class)?;
        return Some((class, text(case.value)));
    }

    fn enum_arms(&self, r#match: &Match<'_>) -> Option<EnumCases> {
        let mut enumeration: Option<ClassName> = None;
        let mut cases = BTreeSet::new();
        for arm in &r#match.arms {
            let MatchArm::Expression(arm) = arm else {
                return None;
            };
            for condition in &arm.conditions {
                let (class, case) = self.enum_case(condition)?;
                if *enumeration.get_or_insert_with(|| return class.clone()) != class {
                    return None;
                }
                cases.insert(case);
            }
        }
        return enumeration.map(|name| return EnumCases::new(name, cases));
    }

    fn document(&mut self, start: u32) -> Option<String> {
        let docblock = get_docblock_before_position(self.trivia, start)?;
        self.current.parameter_docs = doc::tagged(docblock.value, b"param")
            .into_iter()
            .filter(|typed| return doc::non_empty(typed.kind))
            .filter_map(|typed| {
                return typed
                    .variable
                    .map(|name| return (name.to_vec(), text(typed.kind)));
            })
            .collect();
        return doc::tagged(docblock.value, b"return")
            .first()
            .filter(|typed| return doc::non_empty(typed.kind))
            .map(|typed| return text(typed.kind));
    }

    fn register_return(&mut self, callee: Callee, display: String, declared: Option<String>) {
        let documented = declared.map(|declared| {
            return Documented {
                callee: display,
                declared,
            };
        });
        match self.returns.entry(callee) {
            Entry::Vacant(entry) => {
                entry.insert(documented);
            }
            Entry::Occupied(mut entry) => {
                entry.insert(None);
            }
        }
    }

    fn callee_class(&self, class: &Expression<'_>) -> Option<ClassName> {
        return match class {
            Expression::Self_(_) | Expression::Static(_) => self.member_class().cloned(),
            Expression::Identifier(identifier) => Some(self.names.class(identifier)),
            _ => None,
        };
    }

    fn iterated(&self, expression: &Expression<'_>) -> Option<Iterated> {
        return match expression {
            Expression::Parenthesized(inner) => self.iterated(inner.expression),
            _ if is_this(expression) => None,
            Expression::Variable(Variable::Direct(variable)) => Some(Iterated::Variable {
                name: variable_name(variable.name),
                at: variable.span.start.offset,
            }),
            Expression::Call(Call::Method(call)) if is_this(call.object) => {
                let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                    return None;
                };
                self.member_class()
                    .map(|class| return Iterated::Call(Callee::method(class.clone(), method.value)))
            }
            Expression::Call(Call::StaticMethod(call)) => {
                let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                    return None;
                };
                self.callee_class(call.class)
                    .map(|class| return Iterated::Call(Callee::method(class, method.value)))
            }
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(name) = call.function else {
                    return None;
                };
                Some(Iterated::Call(Callee::Function(self.names.function(name))))
            }
            _ => None,
        };
    }

    fn subject(&self, expression: &Expression<'_>) -> Option<Subject> {
        return match expression {
            Expression::Parenthesized(inner) => self.subject(inner.expression),
            _ if is_this(expression) => self
                .current
                .this
                .as_ref()
                .filter(|this| return this.kind == ClassKind::Enum)
                .map(|this| return Subject::Typed(SubjectType::Class(this.name.clone()))),
            Expression::Variable(Variable::Direct(variable)) => Some(Subject::Variable {
                name: variable_name(variable.name),
                at: variable.span.start.offset,
            }),
            Expression::Access(Access::Property(access)) if is_this(access.object) => {
                let ClassLikeMemberSelector::Identifier(property) = &access.property else {
                    return None;
                };
                self.member_class().map(|class| {
                    return Subject::Typed(SubjectType::Property {
                        class: class.clone(),
                        name: property.value.into(),
                    });
                })
            }
            _ => None,
        };
    }

    fn push(&mut self, scope: Scope) {
        let parent = mem::replace(&mut self.current, scope);
        self.parents.push(parent);
    }

    fn enter_declaration(
        &mut self,
        declaration: RawDeclaration,
        span: mago_span::Span,
        nesting: Nesting,
    ) {
        let root = match nesting {
            Nesting::Root => declaration.clone(),
            Nesting::Nested => self.current.root.clone(),
        };
        let deferred = self.current.deferred || self.current.constant;
        self.push(Scope::new(
            RawKey::Declaration(declaration),
            ByteSpan::of(span),
            root,
            deferred,
        ));
    }

    fn enter_closure(&mut self, closure: RawClosure, span: mago_span::Span) {
        self.closures = self.closures.saturating_add(1);
        let placement = Placement {
            order: self.closures,
            root: self.current.root.clone(),
            deferred: self.current.deferred || self.current.constant,
        };
        let root = placement.root.clone();
        let deferred = placement.deferred;
        self.push(Scope::new(
            RawKey::Closure { closure, placement },
            ByteSpan::of(span),
            root,
            deferred,
        ));
    }

    fn leave(&mut self) {
        if let Some(parent) = self.parents.pop() {
            let done = mem::replace(&mut self.current, parent);
            self.finished.push(done.finish());
        }
    }

    fn constant(&mut self, walk: impl FnOnce(&mut Self)) {
        let saved = mem::replace(&mut self.current.constant, true);
        walk(self);
        self.current.constant = saved;
    }

    fn record(&mut self, span: ByteSpan, shape: Shape<ByteSpan>) -> Option<ConstructId<ByteSpan>> {
        if self.current.constant {
            return None;
        }
        let id = ConstructId {
            span,
            kind: shape.kind(),
        };
        self.current
            .function
            .constructs
            .push(RawConstruct { span, shape });
        return Some(id);
    }

    fn site(
        &mut self,
        construct: Option<ConstructId<ByteSpan>>,
        class: SiteClass,
        claim: Vec<ByteSpan>,
        detail: Detail,
    ) {
        if let Some(construct) = construct {
            self.current.function.sites.push(Site {
                class,
                claim,
                construct,
                detail,
            });
        }
    }

    fn branch(
        &mut self,
        span: mago_span::Span,
        kind: BranchKind,
        class: SiteClass,
        claim: mago_span::Span,
    ) {
        let id = self.record(ByteSpan::of(span), Shape::Branch(kind));
        self.site(id, class, vec![ByteSpan::of(claim)], Detail::Whole);
    }

    fn condition(&mut self, condition: &Expression<'_>, kind: BranchKind) {
        self.walk_expression(condition, &mut ());
        self.branch(
            condition.span(),
            kind,
            SiteClass::Condition,
            compiled_last(condition).span(),
        );
    }

    fn statements(&mut self, statements: &Sequence<'_, Statement<'_>>) {
        for statement in statements {
            self.walk_statement(statement, &mut ());
        }
    }

    fn looped(&mut self, walk: impl FnOnce(&mut Self)) {
        self.current.unwind.push(Unwind::Loop);
        walk(self);
        self.current.unwind.pop();
    }

    fn unwind_finally(&mut self, claim: ByteSpan, levels: Option<u64>) {
        let mut loops_left = levels;
        let mut finals = Vec::new();
        for frame in self.current.unwind.iter().rev() {
            match frame {
                Unwind::Finally(id) => finals.push(*id),
                Unwind::Loop => match loops_left {
                    Some(1) => break,
                    Some(count) => loops_left = Some(count.saturating_sub(1)),
                    None => {}
                },
            }
        }
        for id in finals {
            self.site(Some(id), SiteClass::Finally, vec![claim], Detail::Whole);
        }
    }

    fn located_loop(&mut self, span: mago_span::Span, kind: LoopKind, claim: ByteSpan) {
        let shape = Shape::Loop {
            kind,
            non_empty: None,
        };
        let id = self.record(ByteSpan::of(span), shape);
        self.site(id, SiteClass::LoopTest, vec![claim], Detail::Whole);
    }

    fn enter_class(&mut self, name: &[u8], kind: ClassKind) {
        let qualified = self.names.qualify(name);
        self.contexts.push(Some(ClassContext {
            name: ClassName::new(&qualified),
            kind,
        }));
        let class = RawClass::Named(qualified);
        self.classes.push(class);
    }

    fn leave_class(&mut self) {
        self.contexts.pop();
        self.classes.pop();
    }
}

impl<'ast, 'arena> MutWalker<'ast, 'arena, ()> for Collector<'_> {
    fn walk_in_namespace(&mut self, namespace: &'ast Namespace<'arena>, (): &mut ()) {
        self.names.enter(namespace.name.as_ref());
    }

    fn walk_out_namespace(&mut self, _: &'ast Namespace<'arena>, (): &mut ()) {
        self.names.leave();
    }

    fn walk_in_use(&mut self, r#use: &'ast Use<'arena>, (): &mut ()) {
        match &r#use.items {
            UseItems::Sequence(sequence) => {
                for item in &sequence.items {
                    self.names.import_class(None, item);
                }
            }
            UseItems::MixedList(list) => {
                for item in &list.items {
                    match item.r#type {
                        None => self.names.import_class(Some(&list.namespace), &item.item),
                        Some(UseType::Function(_)) => {
                            self.names
                                .import_function(Some(&list.namespace), &item.item);
                        }
                        Some(UseType::Const(_)) => {}
                    }
                }
            }
            UseItems::TypedSequence(sequence) => {
                if matches!(sequence.r#type, UseType::Function(_)) {
                    for item in &sequence.items {
                        self.names.import_function(None, item);
                    }
                }
            }
            UseItems::TypedList(list) => {
                if matches!(list.r#type, UseType::Function(_)) {
                    for item in &list.items {
                        self.names.import_function(Some(&list.namespace), item);
                    }
                }
            }
        }
    }

    fn walk_in_plain_property(&mut self, property: &'ast PlainProperty<'arena>, (): &mut ()) {
        let Some(class) = self.lexical_class().cloned() else {
            return;
        };
        for item in &property.items {
            self.property_type(class.clone(), property_name(item), property.hint.as_ref());
        }
    }

    fn walk_in_unary_prefix(&mut self, unary: &'ast UnaryPrefix<'arena>, (): &mut ()) {
        if matches!(
            unary.operator,
            UnaryPrefixOperator::PreIncrement(_)
                | UnaryPrefixOperator::PreDecrement(_)
                | UnaryPrefixOperator::Reference(_)
        ) {
            self.write(unary.operand);
        }
    }

    fn walk_in_unary_postfix(&mut self, unary: &'ast UnaryPostfix<'arena>, (): &mut ()) {
        self.write(unary.operand);
    }

    fn walk_in_unset(&mut self, unset: &'ast Unset<'arena>, (): &mut ()) {
        for value in &unset.values {
            self.write(value);
        }
    }

    fn walk_in_global(&mut self, global: &'ast Global<'arena>, (): &mut ()) {
        for variable in &global.variables {
            match variable {
                Variable::Direct(variable) => self.write_variable(variable),
                Variable::Indirect(_) | Variable::Nested(_) => {
                    self.current.bindings.make_opaque();
                }
            }
        }
    }

    fn walk_in_static_item(&mut self, item: &'ast StaticItem<'arena>, (): &mut ()) {
        match item {
            StaticItem::Abstract(item) => self.write_variable(&item.variable),
            StaticItem::Concrete(item) => self.write_variable(&item.variable),
        }
    }

    fn walk_in_positional_argument(
        &mut self,
        argument: &'ast PositionalArgument<'arena>,
        (): &mut (),
    ) {
        if let Expression::Variable(Variable::Direct(variable)) = argument.value {
            self.write_variable(variable);
        }
    }

    fn walk_in_named_argument(&mut self, argument: &'ast NamedArgument<'arena>, (): &mut ()) {
        if let Expression::Variable(Variable::Direct(variable)) = argument.value {
            self.write_variable(variable);
        }
    }

    fn walk_in_indirect_variable(&mut self, _: &'ast IndirectVariable<'arena>, (): &mut ()) {
        self.current.bindings.make_opaque();
    }

    fn walk_in_nested_variable(&mut self, _: &'ast NestedVariable<'arena>, (): &mut ()) {
        self.current.bindings.make_opaque();
    }

    fn walk_in_construct(&mut self, construct: &'ast LanguageConstruct<'arena>, (): &mut ()) {
        if matches!(
            construct,
            LanguageConstruct::Eval(_)
                | LanguageConstruct::Include(_)
                | LanguageConstruct::IncludeOnce(_)
                | LanguageConstruct::Require(_)
                | LanguageConstruct::RequireOnce(_)
        ) {
            self.current.bindings.make_opaque();
        }
    }

    fn walk_in_function_call(&mut self, call: &'ast FunctionCall<'arena>, (): &mut ()) {
        let Expression::Identifier(name) = call.function else {
            return;
        };
        let name = identifier_bytes(name);
        let last = name
            .rsplit(|&byte| return byte == b'\\')
            .next()
            .unwrap_or(name);
        if last.eq_ignore_ascii_case(b"extract") {
            self.current.bindings.make_opaque();
        }
    }

    fn walk_in_class(&mut self, class: &'ast Class<'arena>, (): &mut ()) {
        self.enter_class(class.name.value, ClassKind::Other);
    }

    fn walk_out_class(&mut self, _: &'ast Class<'arena>, (): &mut ()) {
        self.leave_class();
    }

    fn walk_in_interface(&mut self, interface: &'ast Interface<'arena>, (): &mut ()) {
        self.enter_class(interface.name.value, ClassKind::Other);
    }

    fn walk_out_interface(&mut self, _: &'ast Interface<'arena>, (): &mut ()) {
        self.leave_class();
    }

    fn walk_in_trait(&mut self, r#trait: &'ast Trait<'arena>, (): &mut ()) {
        self.enter_class(r#trait.name.value, ClassKind::Other);
    }

    fn walk_out_trait(&mut self, _: &'ast Trait<'arena>, (): &mut ()) {
        self.leave_class();
    }

    fn walk_in_enum(&mut self, r#enum: &'ast Enum<'arena>, (): &mut ()) {
        self.enter_class(r#enum.name.value, ClassKind::Enum);
        let cases = r#enum
            .members
            .iter()
            .filter_map(|member| {
                let ClassLikeMember::EnumCase(case) = member else {
                    return None;
                };
                let name = match &case.item {
                    EnumCaseItem::Unit(item) => item.name.value,
                    EnumCaseItem::Backed(item) => item.name.value,
                };
                return Some(encoding::encode(name).into_owned());
            })
            .collect();
        if let Some(Some(context)) = self.contexts.last() {
            self.enums.push(EnumCases::new(context.name.clone(), cases));
        }
    }

    fn walk_out_enum(&mut self, _: &'ast Enum<'arena>, (): &mut ()) {
        self.leave_class();
    }

    fn walk_anonymous_class(&mut self, class: &'ast AnonymousClass<'arena>, context: &mut ()) {
        if let Some(arguments) = &class.argument_list {
            self.walk_partial_argument_list(arguments, context);
        }
        let span = ByteSpan::new(
            class.class.span.start.offset,
            class.right_brace.start.offset,
        );
        self.anonymous_classes.push(span);
        self.classes.push(RawClass::Anonymous(span));
        self.contexts.push(None);
        for member in &class.members {
            self.walk_class_like_member(member, context);
        }
        self.leave_class();
    }

    fn walk_in_statement(&mut self, statement: &'ast Statement<'arena>, (): &mut ()) {
        if encloses(statement) {
            self.enclosing_statements = self.enclosing_statements.saturating_add(1);
        }
        self.annotate(statement);
    }

    fn walk_out_statement(&mut self, statement: &'ast Statement<'arena>, (): &mut ()) {
        if encloses(statement) {
            self.enclosing_statements = self.enclosing_statements.saturating_sub(1);
        }
    }

    fn walk_in_function(&mut self, function: &'ast Function<'arena>, (): &mut ()) {
        let name = self.names.qualify(function.name.value);
        let nesting = if self.parents.is_empty() && self.enclosing_statements == 0 {
            Nesting::Root
        } else {
            Nesting::Nested
        };
        let callee = Callee::Function(name.to_ascii_lowercase().into_boxed_slice());
        let display = text(&name);
        self.enter_declaration(RawDeclaration::Function { name }, function.span(), nesting);
        let returns = self.document(function.span().start.offset);
        self.register_return(callee, display, returns);
    }

    fn walk_out_function(&mut self, _: &'ast Function<'arena>, (): &mut ()) {
        self.leave();
    }

    fn walk_in_method(&mut self, method: &'ast Method<'arena>, (): &mut ()) {
        let key = RawDeclaration::Method {
            class: self.classes.last().cloned(),
            method: method.name.value.to_vec(),
            at: method.name.span.start.offset,
        };
        self.enter_declaration(key, method.span(), Nesting::Root);
        self.current.this = self.contexts.last().cloned().flatten();
        let returns = self.document(method.span().start.offset);
        if let Some(class) = self.member_class().cloned() {
            let display = format!("{class}::{}", text(method.name.value));
            self.register_return(Callee::method(class, method.name.value), display, returns);
        }
    }

    fn walk_out_method(&mut self, _: &'ast Method<'arena>, (): &mut ()) {
        self.leave();
    }

    fn walk_in_closure(&mut self, closure: &'ast Closure<'arena>, (): &mut ()) {
        let key = RawClosure::Braced {
            start: closure.function.span.start.offset,
            end: closure.body.right_brace.start.offset,
        };
        for captured in closure
            .use_clause
            .iter()
            .flat_map(|clause| return clause.variables.iter())
            .filter(|captured| return captured.ampersand.is_some())
        {
            self.write_variable(&captured.variable);
        }
        self.enter_closure(key, closure.span());
        self.document(closure.span().start.offset);
    }

    fn walk_out_closure(&mut self, _: &'ast Closure<'arena>, (): &mut ()) {
        self.leave();
    }

    fn walk_in_arrow_function(&mut self, arrow: &'ast ArrowFunction<'arena>, (): &mut ()) {
        let key = RawClosure::Arrow {
            start: arrow.r#fn.span.start.offset,
            body_end: arrow.expression.span().end.offset,
        };
        self.enter_closure(key, arrow.span());
        self.document(arrow.span().start.offset);
    }

    fn walk_out_arrow_function(&mut self, _: &'ast ArrowFunction<'arena>, (): &mut ()) {
        self.leave();
    }

    fn walk_in_hooked_property(&mut self, property: &'ast HookedProperty<'arena>, (): &mut ()) {
        self.properties
            .push(variable_name(property_name(&property.item)));
        if let Some(class) = self.lexical_class().cloned() {
            self.property_type(class, property_name(&property.item), property.hint.as_ref());
        }
    }

    fn walk_out_hooked_property(&mut self, _: &'ast HookedProperty<'arena>, (): &mut ()) {
        self.properties.pop();
    }

    fn walk_in_function_like_parameter(
        &mut self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        (): &mut (),
    ) {
        if parameter.hooks.is_some() {
            self.properties.push(variable_name(parameter.variable.name));
        }
        if !parameter.modifiers.is_empty()
            && let Some(class) = self.member_class().cloned()
        {
            self.property_type(class, parameter.variable.name, parameter.hint.as_ref());
        }
        if parameter.ampersand.is_some() || parameter.ellipsis.is_some() {
            return;
        }
        let name = variable_name(parameter.variable.name);
        let declared = parameter
            .hint
            .as_ref()
            .and_then(|hint| return self.hint_class(hint, self.member_class()))
            .map(Declared::Class)
            .or_else(|| {
                return self
                    .current
                    .parameter_docs
                    .iter()
                    .find(|(documented, _)| return *documented == name)
                    .map(|(_, declared)| return Declared::NonEmpty(declared.clone()));
            });
        if let Some(declared) = declared {
            self.current.bindings.parameter(&name, declared);
        }
    }

    fn walk_out_function_like_parameter(
        &mut self,
        parameter: &'ast FunctionLikeParameter<'arena>,
        (): &mut (),
    ) {
        if parameter.hooks.is_some() {
            self.properties.pop();
        }
    }

    fn walk_in_property_hook(&mut self, hook: &'ast PropertyHook<'arena>, (): &mut ()) {
        let key = RawDeclaration::Hook {
            class: self.classes.last().cloned(),
            property: self.properties.last().cloned(),
            hook: hook.name.value.to_vec(),
            at: hook.name.span.start.offset,
        };
        self.enter_declaration(key, hook.span(), Nesting::Root);
        self.current.this = self.contexts.last().cloned().flatten();
    }

    fn walk_out_property_hook(&mut self, _: &'ast PropertyHook<'arena>, (): &mut ()) {
        self.leave();
    }

    fn walk_attribute_list(&mut self, list: &'ast AttributeList<'arena>, context: &mut ()) {
        self.constant(|walker| return walk_attribute_list_mut(walker, list, context));
    }

    fn walk_function_like_parameter_default_value(
        &mut self,
        value: &'ast FunctionLikeParameterDefaultValue<'arena>,
        context: &mut (),
    ) {
        self.constant(|walker| {
            return walk_function_like_parameter_default_value_mut(walker, value, context);
        });
    }

    fn walk_class_like_constant(
        &mut self,
        constant: &'ast ClassLikeConstant<'arena>,
        context: &mut (),
    ) {
        self.constant(|walker| return walk_class_like_constant_mut(walker, constant, context));
    }

    fn walk_enum_case(&mut self, case: &'ast EnumCase<'arena>, context: &mut ()) {
        self.constant(|walker| return walk_enum_case_mut(walker, case, context));
    }

    fn walk_property_concrete_item(
        &mut self,
        item: &'ast PropertyConcreteItem<'arena>,
        context: &mut (),
    ) {
        self.constant(|walker| return walk_property_concrete_item_mut(walker, item, context));
    }

    fn walk_constant(&mut self, constant: &'ast Constant<'arena>, context: &mut ()) {
        self.constant(|walker| return walk_constant_mut(walker, constant, context));
    }

    fn walk_if(&mut self, r#if: &'ast If<'arena>, context: &mut ()) {
        self.condition(r#if.condition, BranchKind::If);
        match &r#if.body {
            IfBody::Statement(body) => {
                self.walk_statement(body.statement, context);
                for clause in &body.else_if_clauses {
                    self.condition(clause.condition, BranchKind::ElseIf);
                    self.walk_statement(clause.statement, context);
                }
                if let Some(clause) = &body.else_clause {
                    self.walk_statement(clause.statement, context);
                }
            }
            IfBody::ColonDelimited(body) => {
                self.statements(&body.statements);
                for clause in &body.else_if_clauses {
                    self.condition(clause.condition, BranchKind::ElseIf);
                    self.statements(&clause.statements);
                }
                if let Some(clause) = &body.else_clause {
                    self.statements(&clause.statements);
                }
            }
        }
    }

    fn walk_conditional(&mut self, conditional: &'ast Conditional<'arena>, context: &mut ()) {
        self.walk_expression(conditional.condition, context);
        let claim = compiled_last(conditional.condition).span();
        if let Some(then) = conditional.then {
            self.branch(
                conditional.span(),
                BranchKind::Ternary,
                SiteClass::Condition,
                claim,
            );
            self.walk_expression(then, context);
        } else {
            self.branch(
                conditional.span(),
                BranchKind::ShortTernary,
                SiteClass::ShortTernary,
                claim,
            );
        }
        self.walk_expression(conditional.r#else, context);
    }

    fn walk_binary(&mut self, binary: &'ast Binary<'arena>, context: &mut ()) {
        let branch = match binary.operator {
            BinaryOperator::NullCoalesce(_) => Some((BranchKind::Coalesce, SiteClass::Coalesce)),
            BinaryOperator::And(_) => Some((BranchKind::And, SiteClass::ShortCircuit)),
            BinaryOperator::Or(_) => Some((BranchKind::Or, SiteClass::ShortCircuit)),
            BinaryOperator::LowAnd(_) => Some((BranchKind::LogicalAnd, SiteClass::ShortCircuit)),
            BinaryOperator::LowOr(_) => Some((BranchKind::LogicalOr, SiteClass::ShortCircuit)),
            _ => None,
        };
        self.walk_expression(binary.lhs, context);
        if let Some((kind, class)) = branch {
            self.branch(binary.span(), kind, class, compiled_last(binary.lhs).span());
        }
        self.walk_expression(binary.rhs, context);
    }

    fn walk_assignment(&mut self, assignment: &'ast Assignment<'arena>, context: &mut ()) {
        self.write(assignment.lhs);
        if matches!(assignment.operator, AssignmentOperator::Coalesce(_)) {
            self.walk_expression(assignment.lhs, context);
            self.branch(
                assignment.span(),
                BranchKind::CoalesceAssign,
                SiteClass::Coalesce,
                compiled_last(assignment.lhs).span(),
            );
            self.walk_expression(assignment.rhs, context);
            return;
        }
        if is_destructuring(assignment.lhs) {
            self.walk_expression(assignment.rhs, context);
            self.walk_expression(assignment.lhs, context);
            return;
        }
        self.walk_expression(assignment.lhs, context);
        self.walk_expression(assignment.rhs, context);
    }

    fn walk_isset_construct(&mut self, isset: &'ast IssetConstruct<'arena>, context: &mut ()) {
        let values = isset.values.as_slice();
        let Some(first) = values.first() else {
            return;
        };
        for (value, next) in values
            .iter()
            .zip(values.iter().skip(1).map(Some).chain([None]))
        {
            self.walk_expression(value, context);
            if let Some(next) = next {
                let id = self.record(
                    ByteSpan::between(first.span(), next.span()),
                    Shape::Branch(BranchKind::Isset),
                );
                self.site(
                    id,
                    SiteClass::ShortCircuit,
                    vec![ByteSpan::of(compiled_last(value).span())],
                    Detail::Whole,
                );
            }
        }
    }

    fn walk_null_safe_property_access(
        &mut self,
        access: &'ast NullSafePropertyAccess<'arena>,
        context: &mut (),
    ) {
        self.walk_expression(access.object, context);
        self.branch(
            access.span(),
            BranchKind::NullsafeProperty,
            SiteClass::Nullsafe,
            compiled_last(access.object).span(),
        );
        self.walk_class_like_member_selector(&access.property, context);
    }

    fn walk_null_safe_method_call(
        &mut self,
        call: &'ast NullSafeMethodCall<'arena>,
        context: &mut (),
    ) {
        self.walk_expression(call.object, context);
        self.branch(
            call.span(),
            BranchKind::NullsafeMethodCall,
            SiteClass::Nullsafe,
            compiled_last(call.object).span(),
        );
        self.walk_class_like_member_selector(&call.method, context);
        self.walk_argument_list(&call.argument_list, context);
    }

    fn walk_match(&mut self, r#match: &'ast Match<'arena>, context: &mut ()) {
        self.walk_expression(r#match.expression, context);
        let mut claim = vec![ByteSpan::of(r#match.expression.span())];
        for arm in &r#match.arms {
            if let MatchArm::Expression(arm) = arm {
                for condition in &arm.conditions {
                    self.walk_expression(condition, context);
                    claim.push(ByteSpan::of(condition.span()));
                }
            }
        }
        for arm in &r#match.arms {
            let body = match arm {
                MatchArm::Expression(arm) => arm.expression,
                MatchArm::Default(arm) => arm.expression,
            };
            self.walk_expression(body, context);
        }
        let shape = Shape::Match {
            arms: r#match
                .arms
                .iter()
                .map(|arm| return ByteSpan::of(arm.span()))
                .collect(),
            default: r#match
                .arms
                .iter()
                .position(|arm| return matches!(arm, MatchArm::Default(_))),
            covers: None,
        };
        let enum_subject = self
            .enum_arms(r#match)
            .zip(self.subject(r#match.expression));
        let id = self.record(ByteSpan::of(r#match.span()), shape);
        if let (Some(_), Some((arms, subject))) = (id, enum_subject) {
            let construct = self.current.function.constructs.len().saturating_sub(1);
            self.current.enum_subjects.push(EnumSubject {
                construct,
                subject,
                arms,
            });
        }
        self.site(id, SiteClass::Arms, claim, Detail::Whole);
    }

    fn walk_switch(&mut self, switch: &'ast Switch<'arena>, context: &mut ()) {
        self.walk_expression(switch.expression, context);
        let cases = switch_cases(&switch.body);
        let subject = switch_subject(switch.expression);
        let shape = Shape::Switch {
            subject,
            clauses: clause_shapes(cases),
        };
        let id = self.record(ByteSpan::of(switch.span()), shape);
        let mut claim = vec![ByteSpan::of(switch.expression.span())];
        for (index, case) in cases.iter().enumerate() {
            if let SwitchCase::Expression(case) = case {
                self.walk_expression(case.expression, context);
                let condition = ByteSpan::of(case.expression.span());
                claim.push(condition);
                if subject == SwitchSubject::False {
                    self.site(
                        id,
                        SiteClass::Condition,
                        vec![condition],
                        Detail::Case(index),
                    );
                }
            }
        }
        self.looped(|walker| {
            for case in cases {
                walker.statements(case_statements(case));
            }
        });
        self.site(id, SiteClass::Arms, claim, Detail::Whole);
    }

    fn walk_foreach(&mut self, foreach: &'ast Foreach<'arena>, context: &mut ()) {
        self.walk_expression(foreach.expression, context);
        let claim = ByteSpan::of(foreach.expression.span());
        let shape = Shape::Loop {
            kind: LoopKind::Foreach,
            non_empty: None,
        };
        let iterated = self.iterated(foreach.expression);
        let id = self.record(ByteSpan::of(foreach.span()), shape);
        if let (Some(_), Some(iterated)) = (id, iterated) {
            let construct = self.current.function.constructs.len().saturating_sub(1);
            self.current.iterated.push((construct, iterated));
        }
        self.site(id, SiteClass::LoopEntry, vec![claim], Detail::Whole);
        self.site(id, SiteClass::LoopTest, vec![claim], Detail::Whole);
        self.looped(|walker| {
            match &foreach.target {
                ForeachTarget::Value(target) => {
                    walker.write(target.value);
                    walker.walk_expression(target.value, &mut ());
                }
                ForeachTarget::KeyValue(target) => {
                    walker.write(target.value);
                    walker.write(target.key);
                    walker.walk_expression(target.value, &mut ());
                    walker.walk_expression(target.key, &mut ());
                }
            }
            walker.walk_foreach_body(&foreach.body, &mut ());
        });
    }

    fn walk_for(&mut self, r#for: &'ast For<'arena>, context: &mut ()) {
        for initialization in &r#for.initializations {
            self.walk_expression(initialization, context);
        }
        self.looped(|walker| return walker.walk_for_body(&r#for.body, &mut ()));
        for increment in &r#for.increments {
            self.walk_expression(increment, context);
        }
        for condition in &r#for.conditions {
            self.walk_expression(condition, context);
        }
        let claim = match (r#for.conditions.first(), r#for.conditions.last()) {
            (Some(first), Some(last)) => ByteSpan::between(first.span(), last.span()),
            _ => ByteSpan::of(r#for.span()),
        };
        self.located_loop(r#for.span(), LoopKind::For, claim);
    }

    fn walk_while(&mut self, r#while: &'ast While<'arena>, context: &mut ()) {
        self.looped(|walker| return walker.walk_while_body(&r#while.body, &mut ()));
        self.walk_expression(r#while.condition, context);
        self.located_loop(
            r#while.span(),
            LoopKind::While,
            ByteSpan::of(r#while.condition.span()),
        );
    }

    fn walk_do_while(&mut self, do_while: &'ast DoWhile<'arena>, context: &mut ()) {
        self.looped(|walker| return walker.walk_statement(do_while.statement, &mut ()));
        self.walk_expression(do_while.condition, context);
        self.located_loop(
            do_while.span(),
            LoopKind::DoWhile,
            ByteSpan::of(do_while.condition.span()),
        );
    }

    fn walk_try(&mut self, r#try: &'ast Try<'arena>, context: &mut ()) {
        let finally = r#try.finally_clause.as_ref().and_then(|clause| {
            let shape = Shape::Finally {
                clause: ByteSpan::of(clause.span()),
            };
            return self
                .record(ByteSpan::of(r#try.span()), shape)
                .map(|id| return (id, clause));
        });
        if let Some((id, _)) = finally {
            self.current.unwind.push(Unwind::Finally(id));
        }
        self.walk_block(&r#try.block, context);
        for clause in &r#try.catch_clauses {
            let mut types = Vec::new();
            catch_types(&clause.hint, &mut types);
            let first = types.first().copied();
            let count = types.len();
            if let Some(variable) = &clause.variable {
                self.write_variable(variable);
            }
            let id = self.record(ByteSpan::of(clause.span()), Shape::Catch { types });
            if let Some(first) = first {
                for index in 0..count {
                    self.site(id, SiteClass::Catch, vec![first], Detail::CatchType(index));
                }
            }
            self.walk_block(&clause.block, context);
        }
        if let Some((id, clause)) = finally {
            self.current.unwind.pop();
            let claim = ByteSpan::between(clause.finally.span, clause.block.left_brace);
            self.site(Some(id), SiteClass::Finally, vec![claim], Detail::Whole);
            self.site(
                Some(id),
                SiteClass::FinallyEntry,
                vec![ByteSpan::of(clause.block.span())],
                Detail::Whole,
            );
            self.walk_block(&clause.block, context);
        }
    }

    fn walk_return(&mut self, r#return: &'ast Return<'arena>, context: &mut ()) {
        if let Some(value) = r#return.value {
            self.walk_expression(value, context);
        }
        self.unwind_finally(ByteSpan::of(r#return.span()), None);
    }

    fn walk_break(&mut self, r#break: &'ast Break<'arena>, (): &mut ()) {
        self.unwind_finally(ByteSpan::of(r#break.span()), loop_levels(r#break.level));
    }

    fn walk_continue(&mut self, r#continue: &'ast Continue<'arena>, (): &mut ()) {
        self.unwind_finally(
            ByteSpan::of(r#continue.span()),
            loop_levels(r#continue.level),
        );
    }

    fn walk_goto(&mut self, goto: &'ast Goto<'arena>, (): &mut ()) {
        self.unwind_finally(ByteSpan::of(goto.span()), None);
    }
}
