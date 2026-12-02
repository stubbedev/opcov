use std::collections::BTreeMap;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_database::file::FileId;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Position, Span};
use mago_syntax::cst::{
    AnonymousClass, ArgumentList, ArrowFunction, Assignment, AssignmentOperator, Class,
    ClassLikeMemberSelector, Closure, Enum, Expression, Function, FunctionCall, Literal, Method,
    MethodCall, NullSafeMethodCall, Program, Return, StaticMethodCall, Trait, Variable,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::hierarchy::{Hierarchy, Scope};
use crate::laravel::testing::declared_by_pest;
use crate::laravel::{Forwards, Registrations};
use crate::syntax::{argument_value, class_constant, string_literal};
use crate::types::{Classes, Reading, classes_of};

const CLOSURE: &str = "Closure";
const BIND: &[u8] = b"bind";
const BIND_TO: &[u8] = b"bindTo";
const CALL: &[u8] = b"call";
const FROM_CALLABLE: &[u8] = b"fromCallable";
const STATIC_SCOPE: &str = "static";
const CONSOLE_KERNEL: &str = "Illuminate\\Contracts\\Console\\Kernel";
const CLOSURE_COMMAND: &str = "Illuminate\\Foundation\\Console\\ClosureCommand";
const BLADE_COMPILER: &str = "Illuminate\\View\\Compilers\\BladeCompiler";
const FILESYSTEM_ADAPTER: &str = "Illuminate\\Filesystem\\FilesystemAdapter";
const FACTORY: &str = "Illuminate\\Database\\Eloquent\\Factories\\Factory";

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
pub(crate) struct Closed {
    start: u32,
    end: u32,
}

impl Closed {
    pub(crate) const fn of(span: Span) -> Self {
        return Self {
            start: span.start.offset,
            end: span.end.offset,
        };
    }

    pub(crate) const fn span(self, file: FileId) -> Span {
        return Span::new(file, Position::new(self.start), Position::new(self.end));
    }

    pub(crate) const fn offsets(self) -> (u32, u32) {
        return (self.start, self.end);
    }

    const fn encloses(self, offset: u32) -> bool {
        return self.start < offset && offset < self.end;
    }

    const fn width(self) -> u32 {
        return self.end.saturating_sub(self.start);
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Scoping {
    Lexical,
    Class(String),
    Derived(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Binding {
    Bound {
        this: Option<String>,
        scope: Scoping,
    },
    Unknown,
}

impl Binding {
    fn to(class: &str) -> Self {
        return Self::Bound {
            this: Some(class.to_owned()),
            scope: Scoping::Class(class.to_owned()),
        };
    }

    pub(crate) fn to_one(classes: &[String]) -> Self {
        return match classes {
            [class] => Self::to(class),
            _ => Self::Unknown,
        };
    }

    #[must_use]
    pub(crate) fn merge(self, other: &Self) -> Self {
        if self == *other {
            return self;
        }
        return Self::Unknown;
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Rebinding<'a> {
    Lexical,
    Rebound { scope: Scope<'a> },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Flag {
    On,
    Undecided,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Rebinder {
    Command,
    Directive(Flag),
    TemporaryUrls,
    TemporaryUploadUrls,
    State,
}

impl Rebinder {
    const fn method(self) -> &'static str {
        return match self {
            Self::Command => "command",
            Self::Directive(_) => "directive",
            Self::TemporaryUrls => "buildTemporaryUrlsUsing",
            Self::TemporaryUploadUrls => "buildTemporaryUploadUrlsUsing",
            Self::State => "state",
        };
    }

    const fn base(self) -> &'static str {
        return match self {
            Self::Command => CONSOLE_KERNEL,
            Self::Directive(_) => BLADE_COMPILER,
            Self::TemporaryUrls | Self::TemporaryUploadUrls => FILESYSTEM_ADAPTER,
            Self::State => FACTORY,
        };
    }

    const fn closure_at(self) -> usize {
        return match self {
            Self::Command | Self::Directive(_) => 1,
            Self::TemporaryUrls | Self::TemporaryUploadUrls | Self::State => 0,
        };
    }

    fn binding(self, receiver: &str) -> Binding {
        return match self {
            Self::Command => Binding::to(CLOSURE_COMMAND),
            Self::Directive(Flag::On) => Binding::Bound {
                this: Some(receiver.to_owned()),
                scope: Scoping::Class(BLADE_COMPILER.to_owned()),
            },
            Self::Directive(Flag::Undecided) => Binding::Unknown,
            Self::TemporaryUrls | Self::TemporaryUploadUrls => Binding::to(receiver),
            Self::State => Binding::Bound {
                this: Some(receiver.to_owned()),
                scope: Scoping::Lexical,
            },
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Hook {
    Test,
    Static,
}

const PEST_HOOKS: [(&str, usize, Hook); 6] = [
    ("test", 1, Hook::Test),
    ("it", 1, Hook::Test),
    ("beforeEach", 0, Hook::Test),
    ("afterEach", 0, Hook::Test),
    ("beforeAll", 0, Hook::Static),
    ("afterAll", 0, Hook::Static),
];

#[derive(Debug, Clone, PartialEq, Eq)]
enum Argument {
    Absent,
    Null,
    Static,
    Class(String),
    Value(Span),
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum NewThis {
    Null,
    Object(String),
}

impl NewThis {
    fn object(self) -> Option<String> {
        return match self {
            Self::Null => None,
            Self::Object(class) => Some(class),
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Callee {
    Class(String),
    Value(Span),
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum By {
    Bind { this: Argument, scope: Argument },
    Call { this: Argument },
    Framework { callee: Callee, rebinder: Rebinder },
    Returned { class: String, method: String },
    Pest { function: String, hook: Hook },
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Held {
    Closed(Closed),
    Variable { body: usize, name: String },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Assigned {
    Closure(Closed),
    Other,
}

#[derive(Default)]
pub(crate) struct Rebindings {
    found: Vec<(Held, By)>,
    assigned: BTreeMap<(usize, String), Assigned>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Frame {
    Method(String),
    Closure,
}

#[derive(Default)]
struct Walking {
    rebindings: Rebindings,
    bodies: Vec<usize>,
    opened: usize,
    classes: Vec<Option<String>>,
    frames: Vec<Frame>,
}

impl Walking {
    fn body(&self) -> usize {
        return self.bodies.last().copied().unwrap_or_default();
    }

    fn open(&mut self, frame: Frame) {
        self.opened = self.opened.saturating_add(1);
        self.bodies.push(self.opened);
        self.frames.push(frame);
    }

    fn close(&mut self) {
        self.bodies.pop();
        self.frames.pop();
    }
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

const fn selected<'a>(selector: &'a ClassLikeMemberSelector<'_>) -> Option<&'a [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn nth<'a, 'arena>(
    arguments: &'a ArgumentList<'arena>,
    position: usize,
) -> Option<&'a Expression<'arena>> {
    return arguments.arguments.get(position).map(argument_value);
}

impl Collector<'_, '_> {
    fn is_closure_class(&self, expression: &Expression<'_>) -> bool {
        let Expression::Identifier(identifier) = expression else {
            return false;
        };
        return self
            .names
            .get(identifier)
            .eq_ignore_ascii_case(CLOSURE.as_bytes());
    }

    fn held(&self, expression: &Expression<'_>, walking: &Walking) -> Option<Held> {
        return match expression.unparenthesized() {
            closure @ (Expression::Closure(_) | Expression::ArrowFunction(_)) => {
                Some(Held::Closed(Closed::of(closure.span())))
            }
            Expression::Variable(Variable::Direct(variable)) => Some(Held::Variable {
                body: walking.body(),
                name: text(variable.name),
            }),
            Expression::Call(mago_syntax::cst::Call::StaticMethod(call))
                if self.is_closure_class(call.class)
                    && selected(&call.method).is_some_and(|method| {
                        return method.eq_ignore_ascii_case(FROM_CALLABLE);
                    }) =>
            {
                self.held(nth(&call.argument_list, 0)?, walking)
            }
            _ => None,
        };
    }

    fn literal(&self, expression: &Expression<'_>) -> Option<Closed> {
        return match expression.unparenthesized() {
            closure @ (Expression::Closure(_) | Expression::ArrowFunction(_)) => {
                Some(Closed::of(closure.span()))
            }
            Expression::Call(mago_syntax::cst::Call::StaticMethod(call))
                if self.is_closure_class(call.class)
                    && selected(&call.method).is_some_and(|method| {
                        return method.eq_ignore_ascii_case(FROM_CALLABLE);
                    }) =>
            {
                self.literal(nth(&call.argument_list, 0)?)
            }
            _ => None,
        };
    }

    fn argument(&self, expression: Option<&Expression<'_>>) -> Argument {
        let Some(expression) = expression.map(Expression::unparenthesized) else {
            return Argument::Absent;
        };
        if matches!(expression, Expression::Literal(Literal::Null(_))) {
            return Argument::Null;
        }
        if let Some(class) = class_constant(self.names, expression) {
            return Argument::Class(class);
        }
        if let Some(literal) = string_literal(expression) {
            if literal.eq_ignore_ascii_case(STATIC_SCOPE) {
                return Argument::Static;
            }
            return Argument::Class(literal);
        }
        return Argument::Value(expression.span());
    }

    fn callee(&self, expression: &Expression<'_>, walking: &Walking) -> Option<Callee> {
        return match expression.unparenthesized() {
            Expression::Identifier(identifier) => {
                Some(Callee::Class(text(self.names.get(identifier))))
            }
            Expression::Self_(_) | Expression::Static(_) => {
                walking.classes.last().cloned().flatten().map(Callee::Class)
            }
            other => Some(Callee::Value(other.span())),
        };
    }

    fn rebinder(method: &[u8], arguments: &ArgumentList<'_>) -> Option<Rebinder> {
        let rebinder = [
            Rebinder::Command,
            Rebinder::Directive(Flag::On),
            Rebinder::TemporaryUrls,
            Rebinder::TemporaryUploadUrls,
            Rebinder::State,
        ]
        .into_iter()
        .find(|rebinder| return method.eq_ignore_ascii_case(rebinder.method().as_bytes()))?;
        let Rebinder::Directive(_) = rebinder else {
            return Some(rebinder);
        };
        return match nth(arguments, 2).map(Expression::unparenthesized) {
            None | Some(Expression::Literal(Literal::False(_))) => None,
            Some(Expression::Literal(Literal::True(_))) => Some(Rebinder::Directive(Flag::On)),
            Some(_) => Some(Rebinder::Directive(Flag::Undecided)),
        };
    }

    fn framework(
        &self,
        receiver: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        walking: &mut Walking,
    ) {
        let Some(method) = selected(selector) else {
            return;
        };
        let Some(rebinder) = Self::rebinder(method, arguments) else {
            return;
        };
        let Some(closure) = nth(arguments, rebinder.closure_at())
            .and_then(|argument| return self.held(argument, walking))
        else {
            return;
        };
        let Some(callee) = self.callee(receiver, walking) else {
            return;
        };
        walking
            .rebindings
            .found
            .push((closure, By::Framework { callee, rebinder }));
    }

    fn instance_call(
        &self,
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        walking: &mut Walking,
    ) {
        let method = selected(selector).unwrap_or_default();
        let closure = self.held(object, walking);
        let by = if method.eq_ignore_ascii_case(BIND_TO) {
            Some(By::Bind {
                this: self.argument(nth(arguments, 0)),
                scope: self.argument(nth(arguments, 1)),
            })
        } else if method.eq_ignore_ascii_case(CALL) {
            Some(By::Call {
                this: self.argument(nth(arguments, 0)),
            })
        } else {
            None
        };
        if let (Some(closure), Some(by)) = (closure, by) {
            walking.rebindings.found.push((closure, by));
            return;
        }
        self.framework(object, selector, arguments, walking);
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Walking> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, walking: &mut Walking) {
        walking.classes.push(Some(text(
            self.names.resolve(&class.name).unwrap_or(class.name.value),
        )));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, walking: &mut Walking) {
        walking.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, walking: &mut Walking) {
        walking.classes.push(Some(text(
            self.names.resolve(&used.name).unwrap_or(used.name.value),
        )));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, walking: &mut Walking) {
        walking.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, walking: &mut Walking) {
        walking.classes.push(Some(text(
            self.names
                .resolve(&enumeration.name)
                .unwrap_or(enumeration.name.value),
        )));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, walking: &mut Walking) {
        walking.classes.pop();
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, walking: &mut Walking) {
        walking.classes.push(None);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, walking: &mut Walking) {
        walking.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, walking: &mut Walking) {
        walking.open(Frame::Method(text(method.name.value)));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, walking: &mut Walking) {
        walking.close();
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, walking: &mut Walking) {
        walking.open(Frame::Closure);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, walking: &mut Walking) {
        walking.close();
    }

    fn walk_in_closure(&self, _: &'ast Closure<'arena>, walking: &mut Walking) {
        walking.open(Frame::Closure);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, walking: &mut Walking) {
        walking.close();
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, walking: &mut Walking) {
        walking.frames.push(Frame::Closure);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, walking: &mut Walking) {
        walking.frames.pop();
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, walking: &mut Walking) {
        let (AssignmentOperator::Assign(_), Expression::Variable(Variable::Direct(variable))) =
            (&assignment.operator, assignment.lhs)
        else {
            return;
        };
        let key = (walking.body(), text(variable.name));
        let assigned = match (
            walking.rebindings.assigned.contains_key(&key),
            self.literal(assignment.rhs),
        ) {
            (false, Some(closed)) => Assigned::Closure(closed),
            _ => Assigned::Other,
        };
        walking.rebindings.assigned.insert(key, assigned);
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, walking: &mut Walking) {
        let (Some(value), Some(Frame::Method(method)), Some(Some(class))) = (
            statement.value,
            walking.frames.last(),
            walking.classes.last(),
        ) else {
            return;
        };
        let Some(closed) = self.literal(value) else {
            return;
        };
        let by = By::Returned {
            class: class.clone(),
            method: method.clone(),
        };
        walking.rebindings.found.push((Held::Closed(closed), by));
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, walking: &mut Walking) {
        let Expression::Identifier(identifier) = call.function else {
            return;
        };
        let written = text(identifier.value());
        let function = written.rsplit('\\').next().unwrap_or_default();
        let Some((name, at, hook)) = PEST_HOOKS
            .iter()
            .find(|(name, _, _)| return name.eq_ignore_ascii_case(function))
        else {
            return;
        };
        let Some(closure) =
            nth(&call.argument_list, *at).and_then(|argument| return self.held(argument, walking))
        else {
            return;
        };
        let by = By::Pest {
            function: (*name).to_owned(),
            hook: *hook,
        };
        walking.rebindings.found.push((closure, by));
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, walking: &mut Walking) {
        self.instance_call(call.object, &call.method, &call.argument_list, walking);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        walking: &mut Walking,
    ) {
        self.instance_call(call.object, &call.method, &call.argument_list, walking);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        walking: &mut Walking,
    ) {
        let binds = self.is_closure_class(call.class)
            && selected(&call.method)
                .is_some_and(|method| return method.eq_ignore_ascii_case(BIND));
        if !binds {
            self.framework(call.class, &call.method, &call.argument_list, walking);
            return;
        }
        let Some(closure) =
            nth(&call.argument_list, 0).and_then(|argument| return self.held(argument, walking))
        else {
            return;
        };
        let by = By::Bind {
            this: self.argument(nth(&call.argument_list, 1)),
            scope: self.argument(nth(&call.argument_list, 2)),
        };
        walking.rebindings.found.push((closure, by));
    }
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Rebindings {
    let mut walking = Walking::default();
    Collector { names }.walk_program(program, &mut walking);
    return walking.rebindings;
}

pub(crate) struct Deciding<'d> {
    pub(crate) hierarchy: Hierarchy<'d>,
    pub(crate) artifacts: Option<&'d AnalysisArtifacts>,
    pub(crate) forwards: &'d Forwards,
    pub(crate) registrations: &'d Registrations,
    pub(crate) case: &'d str,
}

impl Deciding<'_> {
    fn classes(&self, span: Span, reading: Reading) -> Classes {
        return self
            .artifacts
            .and_then(|artifacts| return artifacts.get_expression_type(&span))
            .map_or(Classes::unknown(), |union| {
                return classes_of(union, None, reading);
            });
    }

    fn one(classes: &Classes) -> Option<String> {
        return match (classes.is_open(), classes.known()) {
            (false, [class]) => Some(class.clone()),
            _ => None,
        };
    }

    fn this(&self, argument: &Argument) -> Option<NewThis> {
        return match argument {
            Argument::Null => Some(NewThis::Null),
            Argument::Value(span) => {
                Self::one(&self.classes(*span, Reading::Objects)).map(NewThis::Object)
            }
            Argument::Absent | Argument::Static | Argument::Class(_) => None,
        };
    }

    fn scope(&self, argument: &Argument) -> Option<Scoping> {
        return match argument {
            Argument::Absent | Argument::Static => Some(Scoping::Lexical),
            Argument::Class(class) => Some(Scoping::Class(class.clone())),
            Argument::Value(span) => Self::one(&self.classes(*span, Reading::Objects))
                .or_else(|| return Self::one(&self.classes(*span, Reading::ClassNames)))
                .map(Scoping::Class),
            Argument::Null => None,
        };
    }

    fn receivers(&self, callee: &Callee) -> Classes {
        return match callee {
            Callee::Class(class) => Classes::Known(
                self.forwards
                    .get(&class.to_ascii_lowercase())
                    .cloned()
                    .unwrap_or_else(|| return vec![class.clone()]),
            ),
            Callee::Value(span) => self.classes(*span, Reading::Objects),
        };
    }

    fn framework(&self, callee: &Callee, rebinder: Rebinder) -> Option<Binding> {
        let receivers = self.receivers(callee);
        let mut decided: Option<Binding> = None;
        let mut undecided = receivers.is_open();
        for receiver in receivers.known() {
            let base = rebinder.base();
            if self.hierarchy.exists(base) && self.hierarchy.is(receiver, base) {
                let binding = rebinder.binding(receiver);
                decided = Some(match decided {
                    Some(seen) => seen.merge(&binding),
                    None => binding,
                });
                continue;
            }
            undecided |= self
                .hierarchy
                .codebase()
                .get_declaring_method_class(receiver.as_bytes(), rebinder.method().as_bytes())
                .is_none();
        }
        return match (decided, undecided) {
            (None, false) => None,
            (Some(binding), false) => Some(binding),
            (_, true) => Some(Binding::Unknown),
        };
    }

    fn decide(&self, by: &By) -> Option<Binding> {
        return match by {
            By::Bind { this, scope } => Some(self.this(this).zip(self.scope(scope)).map_or(
                Binding::Unknown,
                |(this, scope)| {
                    return Binding::Bound {
                        this: this.object(),
                        scope,
                    };
                },
            )),
            By::Call { this } => Some(
                self.this(this)
                    .and_then(NewThis::object)
                    .map_or(Binding::Unknown, |class| return Binding::to(&class)),
            ),
            By::Framework { callee, rebinder } => self.framework(callee, *rebinder),
            By::Returned { class, method } => self.registrations.mixed(class, method).cloned(),
            By::Pest { function, hook } => declared_by_pest(self.hierarchy.codebase(), function)
                .then(|| {
                    return match hook {
                        Hook::Test => Binding::Bound {
                            this: Some(self.case.to_owned()),
                            scope: Scoping::Derived(self.case.to_owned()),
                        },
                        Hook::Static => Binding::Bound {
                            this: None,
                            scope: Scoping::Derived(self.case.to_owned()),
                        },
                    };
                }),
        };
    }
}

impl Rebindings {
    pub(crate) fn decide(&self, deciding: &Deciding<'_>) -> Bindings {
        let mut bindings = Bindings::default();
        for (held, by) in &self.found {
            let closed = match held {
                Held::Closed(closed) => *closed,
                Held::Variable { body, name } => match self.assigned.get(&(*body, name.clone())) {
                    Some(Assigned::Closure(closed)) => *closed,
                    Some(Assigned::Other) | None => continue,
                },
            };
            if let Some(binding) = deciding.decide(by) {
                bindings.bind(closed, binding);
            }
        }
        return bindings;
    }
}

#[derive(Default)]
pub(crate) struct Bindings(BTreeMap<Closed, Binding>);

impl Bindings {
    fn bind(&mut self, closed: Closed, binding: Binding) {
        let merged = match self.0.remove(&closed) {
            Some(seen) => seen.merge(&binding),
            None => binding,
        };
        self.0.insert(closed, merged);
    }

    pub(crate) fn extend(&mut self, bound: &[(Closed, Binding)]) {
        for (closed, binding) in bound {
            self.bind(*closed, binding.clone());
        }
    }

    pub(crate) fn innermost(&self, offset: u32) -> Option<&Binding> {
        return self
            .0
            .iter()
            .filter(|(closed, _)| return closed.encloses(offset))
            .min_by_key(|(closed, _)| return closed.width())
            .map(|(_, binding)| return binding);
    }
}
