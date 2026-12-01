use std::collections::{BTreeMap, BTreeSet, HashMap, VecDeque};
use std::path::{Path, PathBuf};

use mago_allocator::LocalArena;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    Access, Array, ArrayElement, ArrowFunction, Binary, Call, Class, ClassLikeConstantSelector,
    ClassLikeMember, ClassLikeMemberSelector, Closure, Conditional, DoWhile, Expression, For,
    Foreach, ForeachTarget, If, LegacyArray, Match, Method, MethodCall, Program, Property,
    PropertyItem, Return, Statement, StaticMethodCall, Switch, Throw, Trait, Try, Variable, While,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;

use super::bindings::Condition;
use super::container::{SERVICE_PROVIDER, argument, opens_branch};
use crate::consumers::Untyped;
use crate::index::{IndexError, load};
use crate::members::Lines;
use crate::project::{Application, BOOTSTRAP, Project};
use crate::syntax::{class_or_string, is_this, string_literal};

const APPLICATION: &str = "Illuminate\\Foundation\\Application";
const APPLICATION_BUILDER: &str = "Illuminate\\Foundation\\Configuration\\ApplicationBuilder";
const DEFAULT_PROVIDERS: &str = "Illuminate\\Support\\DefaultProviders";
const LOAD_CONFIGURATION: &str = "Illuminate\\Foundation\\Bootstrap\\LoadConfiguration";
pub(crate) const APP_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\App";
const FRAMEWORK_NAMESPACE: &str = "Illuminate\\";
pub(super) const APP_CONFIG: &str = "app.php";
const PROVIDERS_KEY: &str = "providers";
const PACKAGES_CACHE: &str = "cache/packages.php";
pub(super) const CONFIG_CACHE: &str = "cache/config.php";
pub(super) const APP_KEY: &str = "app";
const ROOT_MANIFEST: &str = "composer.json";
const IGNORE_ALL: &str = "*";
const PACKAGES: &str = "packages";
const NAME: &str = "name";
const EXTRA: &str = "extra";
const LARAVEL: &str = "laravel";
const DONT_DISCOVER: &str = "dont-discover";
const APPLICATION_PROPERTY: &[u8] = b"app";
const APPLICATION_FUNCTION: &str = "app";
const REGISTER: &str = "register";
const BOOT: &str = "boot";
const CONFIGURE: &str = "configure";
const BASE_PROVIDERS: &str = "registerbaseserviceproviders";
const CONSTRUCTOR: &str = "__construct";
const WITH_PROVIDERS: &[u8] = b"withProviders";
const DEFAULTS: &[u8] = b"defaultProviders";
const MERGE: &[u8] = b"merge";
const REPLACE: &[u8] = b"replace";
const EXCEPT: &[u8] = b"except";
const TO_ARRAY: &[u8] = b"toArray";
const DEFERRING: [&[u8]; 2] = [b"booting", b"booted"];
const CACHED_EVENTS: &str = "cache/events.php";
const NAMESPACE_SEPARATOR: char = '\\';

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Provider {
    pub(super) class: String,
    pub(super) condition: Condition,
}

#[derive(Debug, Default)]
pub(crate) struct RegisteredProviders {
    providers: Vec<Provider>,
    executed: BTreeMap<String, Condition>,
    files: BTreeSet<PathBuf>,
    loaded: Vec<File>,
    untyped: Vec<Untyped>,
    events: Option<File>,
}

impl RegisteredProviders {
    pub(crate) const fn events(&self) -> Option<&File> {
        return self.events.as_ref();
    }

    pub(crate) fn classes(&self) -> impl Iterator<Item = &str> {
        return self
            .providers
            .iter()
            .map(|provider| return provider.class.as_str());
    }

    pub(super) fn providers(&self) -> &[Provider] {
        return &self.providers;
    }

    pub(super) fn executed(&self, class: &str) -> Option<Condition> {
        return self.executed.get(&key(class)).copied();
    }

    pub(crate) const fn files(&self) -> &BTreeSet<PathBuf> {
        return &self.files;
    }

    pub(super) fn loaded(&self) -> &[File] {
        return &self.loaded;
    }

    pub(super) fn untyped(&self) -> &[Untyped] {
        return &self.untyped;
    }
}

fn key(class: &str) -> String {
    return class
        .trim_start_matches(NAMESPACE_SEPARATOR)
        .to_ascii_lowercase();
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

const fn either(left: Condition, right: Condition) -> Condition {
    return match (left, right) {
        (Condition::Always, _) | (_, Condition::Always) => Condition::Always,
        (Condition::Conditional, Condition::Conditional) => Condition::Conditional,
    };
}

const fn both(left: Condition, right: Condition) -> Condition {
    return match (left, right) {
        (Condition::Always, Condition::Always) => Condition::Always,
        (Condition::Conditional, _) | (_, Condition::Conditional) => Condition::Conditional,
    };
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Timing {
    Immediate,
    Booting,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Iterated {
    Listed(Vec<String>),
    Property(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Given {
    Class(String),
    Runtime,
    Each(Iterated),
    Unknown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Dispatch {
    Virtual,
    Own,
    Parent,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Step {
    Register {
        given: Given,
        condition: Condition,
        timing: Timing,
        line: u32,
    },
    Call {
        dispatch: Dispatch,
        method: String,
        condition: Condition,
        timing: Timing,
    },
}

#[derive(Debug, Clone)]
struct Declared {
    name: String,
    parent: Option<String>,
    traits: Vec<String>,
    methods: BTreeMap<String, Vec<Step>>,
    properties: BTreeMap<String, Vec<String>>,
    file: PathBuf,
    path: String,
}

fn listed(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> Option<Vec<String>> {
    return values(names, elements(expression)?);
}

fn values(names: &ResolvedNames<'_>, elements: &[ArrayElement<'_>]) -> Option<Vec<String>> {
    return elements
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::Value(value) => class_or_string(names, value.value),
                ArrayElement::KeyValue(_)
                | ArrayElement::Variadic(_)
                | ArrayElement::Missing(_) => None,
            };
        })
        .collect();
}

pub(super) fn elements<'e, 'arena>(
    expression: &'e Expression<'arena>,
) -> Option<&'e [ArrayElement<'arena>]> {
    return match expression.unparenthesized() {
        Expression::Array(Array { elements, .. })
        | Expression::LegacyArray(LegacyArray { elements, .. }) => Some(elements.as_slice()),
        _ => None,
    };
}

pub(super) fn returned<'p, 'arena>(program: &'p Program<'arena>) -> Option<&'p Expression<'arena>> {
    return program.statements.iter().find_map(|statement| {
        return match statement {
            Statement::Return(Return {
                value: Some(value), ..
            }) => Some(*value),
            _ => None,
        };
    });
}

pub(super) fn keyed<'e, 'arena>(
    expression: &'e Expression<'arena>,
    wanted: &str,
) -> Option<&'e Expression<'arena>> {
    return elements(expression)?.iter().find_map(|element| {
        return match element {
            ArrayElement::KeyValue(pair) if string_literal(pair.key).as_deref() == Some(wanted) => {
                Some(pair.value)
            }
            _ => None,
        };
    });
}

pub(super) fn parsed<R>(
    file: &File,
    inspect: impl FnOnce(&Program<'_>, &ResolvedNames<'_>) -> R,
) -> R {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = NameResolver::new(&arena).resolve(program);
    return inspect(program, &names);
}

pub(super) fn optional(project: &Project, path: &Path) -> Result<Option<File>, IndexError> {
    return match load(project, path) {
        Ok(file) => Ok(Some(file)),
        Err(IndexError::Read { error, .. }) if error.kind() == std::io::ErrorKind::NotFound => {
            Ok(None)
        }
        Err(error) => Err(error),
    };
}

pub(super) fn file_path(file: &File) -> String {
    return text(file.name.as_ref());
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Closing {
    Branch,
    Deferred,
}

#[derive(Debug, Clone)]
struct Loop {
    variable: Option<Vec<u8>>,
    iterated: Option<Iterated>,
    counted: bool,
}

#[derive(Default)]
struct Extracted {
    declared: Vec<Declared>,
    current: Option<Declared>,
    method: Option<(String, Vec<Step>)>,
    branching: usize,
    returned: Vec<bool>,
    deferring: Vec<Span>,
    deferred: usize,
    closings: Vec<Closing>,
    loops: Vec<Loop>,
    anonymous: usize,
}

impl Extracted {
    fn condition(&self) -> Condition {
        let conditional =
            self.branching > 0 || self.returned.iter().any(|returned| return *returned);
        return if conditional {
            Condition::Conditional
        } else {
            Condition::Always
        };
    }

    const fn timing(&self) -> Timing {
        return if self.deferred > 0 {
            Timing::Booting
        } else {
            Timing::Immediate
        };
    }

    fn push(&mut self, step: Step) {
        if self.anonymous > 0 {
            return;
        }
        if let Some((_, steps)) = &mut self.method {
            steps.push(step);
        }
    }

    fn enter_closure(&mut self, span: Span) {
        let closing = if self.deferring.contains(&span) {
            self.deferred = self.deferred.saturating_add(1);
            Closing::Deferred
        } else {
            self.branching = self.branching.saturating_add(1);
            Closing::Branch
        };
        self.closings.push(closing);
        self.returned.push(false);
    }

    fn leave_closure(&mut self) {
        self.returned.pop();
        match self.closings.pop() {
            Some(Closing::Deferred) => self.deferred = self.deferred.saturating_sub(1),
            Some(Closing::Branch) => self.branching = self.branching.saturating_sub(1),
            None => {}
        }
    }

    fn exits(&mut self) {
        if self.branching == 0 {
            return;
        }
        if let Some(returned) = self.returned.last_mut() {
            *returned = true;
        }
    }
}

struct Extractor<'e, 'arena> {
    names: &'e ResolvedNames<'arena>,
    lines: &'e Lines,
    file: &'e Path,
    path: &'e str,
}

impl Extractor<'_, '_> {
    fn declared(
        &self,
        name: &[u8],
        parent: Option<String>,
        members: &[ClassLikeMember<'_>],
    ) -> Declared {
        let mut traits = Vec::new();
        let mut properties = BTreeMap::new();
        for member in members {
            match member {
                ClassLikeMember::TraitUse(used) => traits.extend(
                    used.trait_names
                        .iter()
                        .map(|name| return text(self.names.get(name))),
                ),
                ClassLikeMember::Property(Property::Plain(plain)) => {
                    for item in &plain.items {
                        if let PropertyItem::Concrete(item) = item
                            && let Some(values) = listed(self.names, item.value)
                        {
                            properties.insert(text(item.variable.name), values);
                        }
                    }
                }
                _ => {}
            }
        }
        return Declared {
            name: text(name),
            parent,
            traits,
            methods: BTreeMap::new(),
            properties,
            file: self.file.to_path_buf(),
            path: self.path.to_owned(),
        };
    }

    fn current_is(extracted: &Extracted, class: &str) -> bool {
        return extracted
            .current
            .as_ref()
            .is_some_and(|current| return current.name.eq_ignore_ascii_case(class));
    }

    fn current_name(extracted: &Extracted) -> Option<String> {
        return extracted
            .current
            .as_ref()
            .map(|current| return current.name.clone());
    }

    fn is_application(object: &Expression<'_>, extracted: &Extracted) -> bool {
        return match object.unparenthesized() {
            Expression::Access(Access::Property(access)) => {
                is_this(access.object)
                    && matches!(&access.property, ClassLikeMemberSelector::Identifier(property) if property.value == APPLICATION_PROPERTY)
            }
            Expression::Call(Call::Function(call)) => {
                call.argument_list.arguments.is_empty()
                    && matches!(call.function, Expression::Identifier(function) if text(function.value()).trim_start_matches(NAMESPACE_SEPARATOR).eq_ignore_ascii_case(APPLICATION_FUNCTION))
            }
            expression => is_this(expression) && Self::current_is(extracted, APPLICATION),
        };
    }

    fn iterated(&self, expression: &Expression<'_>) -> Option<Iterated> {
        if let Some(values) = listed(self.names, expression) {
            return Some(Iterated::Listed(values));
        }
        let Expression::Access(Access::Property(access)) = expression.unparenthesized() else {
            return None;
        };
        let ClassLikeMemberSelector::Identifier(property) = &access.property else {
            return None;
        };
        return is_this(access.object).then(|| {
            return Iterated::Property(format!("${}", text(property.value)));
        });
    }

    fn class_reference(&self, class: &Expression<'_>, extracted: &Extracted) -> Given {
        return match class {
            Expression::Identifier(identifier) => Given::Class(text(self.names.get(identifier))),
            Expression::Self_(_) => {
                Self::current_name(extracted).map_or(Given::Unknown, Given::Class)
            }
            Expression::Static(_) => Given::Runtime,
            _ => Given::Unknown,
        };
    }

    fn given(&self, expression: &Expression<'_>, extracted: &Extracted) -> Given {
        if let Some(class) = class_or_string(self.names, expression) {
            return Given::Class(class);
        }
        return match expression.unparenthesized() {
            Expression::Access(Access::ClassConstant(access)) if matches!(&access.constant, ClassLikeConstantSelector::Identifier(constant) if constant.value.eq_ignore_ascii_case(crate::syntax::CLASS_CONSTANT)) => {
                self.class_reference(access.class, extracted)
            }
            Expression::Instantiation(instantiation) => {
                self.class_reference(instantiation.class, extracted)
            }
            Expression::Variable(Variable::Direct(variable)) => extracted
                .loops
                .iter()
                .rev()
                .find(|bound| return bound.variable.as_deref() == Some(variable.name))
                .and_then(|bound| return bound.iterated.clone())
                .map_or(Given::Unknown, Given::Each),
            _ => Given::Unknown,
        };
    }

    fn register(
        &self,
        list: &mago_syntax::cst::ArgumentList<'_>,
        span: Span,
        extracted: &mut Extracted,
    ) {
        let given = argument(list, 0, "provider").map_or(Given::Unknown, |provider| {
            return self.given(provider, extracted);
        });
        let step = Step::Register {
            given,
            condition: extracted.condition(),
            timing: extracted.timing(),
            line: self.lines.line(span.start.offset),
        };
        extracted.push(step);
    }

    fn call(dispatch: Dispatch, method: &[u8], extracted: &mut Extracted) {
        let step = Step::Call {
            dispatch,
            method: text(method).to_ascii_lowercase(),
            condition: extracted.condition(),
            timing: extracted.timing(),
        };
        extracted.push(step);
    }
}

macro_rules! branches {
    ($($walk_in:ident, $walk_out:ident, $node:ident;)*) => {
        $(
            fn $walk_in(&self, _: &'ast $node<'arena>, extracted: &mut Extracted) {
                extracted.branching = extracted.branching.saturating_add(1);
            }

            fn $walk_out(&self, _: &'ast $node<'arena>, extracted: &mut Extracted) {
                extracted.branching = extracted.branching.saturating_sub(1);
            }
        )*
    };
}

impl<'ast, 'arena> Walker<'ast, 'arena, Extracted> for Extractor<'_, 'arena> {
    branches! {
        walk_in_if, walk_out_if, If;
        walk_in_switch, walk_out_switch, Switch;
        walk_in_for, walk_out_for, For;
        walk_in_while, walk_out_while, While;
        walk_in_do_while, walk_out_do_while, DoWhile;
        walk_in_try, walk_out_try, Try;
        walk_in_conditional, walk_out_conditional, Conditional;
        walk_in_match, walk_out_match, Match;
    }

    fn walk_in_binary(&self, binary: &'ast Binary<'arena>, extracted: &mut Extracted) {
        if opens_branch(&binary.operator) {
            extracted.branching = extracted.branching.saturating_add(1);
        }
    }

    fn walk_out_binary(&self, binary: &'ast Binary<'arena>, extracted: &mut Extracted) {
        if opens_branch(&binary.operator) {
            extracted.branching = extracted.branching.saturating_sub(1);
        }
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, extracted: &mut Extracted) {
        let iterated = self.iterated(foreach.expression);
        let target = match &foreach.target {
            ForeachTarget::Value(target) => target.value,
            ForeachTarget::KeyValue(target) => target.value,
        };
        let variable = match target {
            Expression::Variable(Variable::Direct(variable)) => Some(variable.name.to_vec()),
            _ => None,
        };
        let counted = !matches!(&iterated, Some(Iterated::Property(_)))
            && !matches!(&iterated, Some(Iterated::Listed(values)) if !values.is_empty());
        if counted {
            extracted.branching = extracted.branching.saturating_add(1);
        }
        extracted.loops.push(Loop {
            variable,
            iterated,
            counted,
        });
    }

    fn walk_out_foreach(&self, _: &'ast Foreach<'arena>, extracted: &mut Extracted) {
        if extracted
            .loops
            .pop()
            .is_some_and(|ended| return ended.counted)
        {
            extracted.branching = extracted.branching.saturating_sub(1);
        }
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, extracted: &mut Extracted) {
        let parent = class
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map(|parent| return text(self.names.get(parent)));
        extracted.current = Some(self.declared(
            self.names.get(&class.name),
            parent,
            class.members.as_slice(),
        ));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, extracted: &mut Extracted) {
        extracted.declared.extend(extracted.current.take());
    }

    fn walk_in_trait(&self, declared: &'ast Trait<'arena>, extracted: &mut Extracted) {
        extracted.current = Some(self.declared(
            self.names.get(&declared.name),
            None,
            declared.members.as_slice(),
        ));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, extracted: &mut Extracted) {
        extracted.declared.extend(extracted.current.take());
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        extracted: &mut Extracted,
    ) {
        extracted.anonymous = extracted.anonymous.saturating_add(1);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        extracted: &mut Extracted,
    ) {
        extracted.anonymous = extracted.anonymous.saturating_sub(1);
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, extracted: &mut Extracted) {
        if extracted.anonymous > 0 || extracted.current.is_none() {
            return;
        }
        extracted.method = Some((text(method.name.value).to_ascii_lowercase(), Vec::new()));
        extracted.branching = 0;
        extracted.returned = vec![false];
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, extracted: &mut Extracted) {
        if extracted.anonymous > 0 {
            return;
        }
        if let (Some((name, steps)), Some(current)) =
            (extracted.method.take(), extracted.current.as_mut())
        {
            current.methods.insert(name, steps);
        }
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, extracted: &mut Extracted) {
        extracted.enter_closure(closure.span());
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, extracted: &mut Extracted) {
        extracted.leave_closure();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        extracted: &mut Extracted,
    ) {
        extracted.enter_closure(arrow.span());
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, extracted: &mut Extracted) {
        extracted.leave_closure();
    }

    fn walk_in_return(&self, _: &'ast Return<'arena>, extracted: &mut Extracted) {
        extracted.exits();
    }

    fn walk_in_throw(&self, _: &'ast Throw<'arena>, extracted: &mut Extracted) {
        extracted.exits();
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, extracted: &mut Extracted) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let application = Self::is_application(call.object, extracted);
        if DEFERRING
            .iter()
            .any(|deferring| return method.value.eq_ignore_ascii_case(deferring))
            && (application || is_this(call.object))
        {
            extracted.deferring.extend(
                argument(&call.argument_list, 0, "callback")
                    .map(|callback| return callback.unparenthesized().span()),
            );
        }
        if application && method.value.eq_ignore_ascii_case(REGISTER.as_bytes()) {
            self.register(&call.argument_list, call.span(), extracted);
            return;
        }
        if is_this(call.object) {
            Self::call(Dispatch::Virtual, method.value, extracted);
        }
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        extracted: &mut Extracted,
    ) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        match call.class {
            Expression::Parent(_) => Self::call(Dispatch::Parent, method.value, extracted),
            Expression::Self_(_) => Self::call(Dispatch::Own, method.value, extracted),
            Expression::Static(_) => Self::call(Dispatch::Virtual, method.value, extracted),
            Expression::Identifier(class)
                if self.names.get(class).eq_ignore_ascii_case(APP_FACADE)
                    && method.value.eq_ignore_ascii_case(REGISTER.as_bytes()) =>
            {
                self.register(&call.argument_list, call.span(), extracted);
            }
            _ => {}
        }
    }
}

fn extracted(file: &File, path: &Path) -> Vec<Declared> {
    return parsed(file, |program, names| {
        let lines = Lines::of(file.contents.as_ref());
        let logical = file_path(file);
        let mut extracted = Extracted::default();
        Extractor {
            names,
            lines: &lines,
            file: path,
            path: &logical,
        }
        .walk_program(program, &mut extracted);
        return extracted.declared;
    });
}

struct Classes<'p> {
    project: &'p Project,
    declared: HashMap<String, Option<Declared>>,
    parsed: BTreeMap<PathBuf, File>,
}

impl<'p> Classes<'p> {
    fn new(project: &'p Project) -> Self {
        return Self {
            project,
            declared: HashMap::new(),
            parsed: BTreeMap::new(),
        };
    }

    fn get(&mut self, class: &str) -> Result<Option<&Declared>, IndexError> {
        let wanted = key(class);
        if !self.declared.contains_key(&wanted) {
            if let Some(path) = self.project.class_file(class)
                && !self.parsed.contains_key(&path)
            {
                let file = load(self.project, &path)?;
                for declared in extracted(&file, &path) {
                    self.declared
                        .entry(key(&declared.name))
                        .or_insert(Some(declared));
                }
                self.parsed.insert(path, file);
            }
            self.declared.entry(wanted.clone()).or_insert(None);
        }
        return Ok(self.declared.get(&wanted).and_then(Option::as_ref));
    }

    fn chain(&mut self, class: &str) -> Result<Vec<Declared>, IndexError> {
        let mut chain: Vec<Declared> = Vec::new();
        let mut next = Some(class.to_owned());
        while let Some(name) = next.take() {
            if chain
                .iter()
                .any(|seen| return seen.name.eq_ignore_ascii_case(&name))
            {
                break;
            }
            let Some(declared) = self.get(&name)?.cloned() else {
                break;
            };
            next.clone_from(&declared.parent);
            chain.push(declared);
        }
        return Ok(chain);
    }

    fn traits(&mut self, declared: &Declared) -> Result<Vec<Declared>, IndexError> {
        let mut found: Vec<Declared> = Vec::new();
        let mut pending: Vec<String> = declared.traits.clone();
        while let Some(name) = pending.pop() {
            if found
                .iter()
                .any(|seen| return seen.name.eq_ignore_ascii_case(&name))
            {
                continue;
            }
            let Some(used) = self.get(&name)?.cloned() else {
                continue;
            };
            pending.extend(used.traits.iter().cloned());
            found.push(used);
        }
        return Ok(found);
    }

    fn method(
        &mut self,
        class: &str,
        method: &str,
    ) -> Result<Option<(Declared, Vec<Step>)>, IndexError> {
        for declared in self.chain(class)? {
            if let Some(steps) = declared.methods.get(method) {
                let steps = steps.clone();
                return Ok(Some((declared, steps)));
            }
            for used in self.traits(&declared)? {
                if let Some(steps) = used.methods.get(method) {
                    let steps = steps.clone();
                    return Ok(Some((declared, steps)));
                }
            }
        }
        return Ok(None);
    }

    fn property(&mut self, class: &str, property: &str) -> Result<Option<Vec<String>>, IndexError> {
        for declared in self.chain(class)? {
            if let Some(values) = declared.properties.get(property) {
                return Ok(Some(values.clone()));
            }
            for used in self.traits(&declared)? {
                if let Some(values) = used.properties.get(property) {
                    return Ok(Some(values.clone()));
                }
            }
        }
        return Ok(None);
    }

    fn executed(&mut self, class: &str) -> Result<Vec<Declared>, IndexError> {
        let mut executed = Vec::new();
        for declared in self.chain(class)? {
            executed.extend(self.traits(&declared)?);
            executed.push(declared);
        }
        return Ok(executed);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Branches {
    Respected,
    Idempotent,
}

struct Running<'r> {
    runtime: &'r str,
    condition: Condition,
    timing: Timing,
    branches: Branches,
}

struct Registering<'p> {
    classes: Classes<'p>,
    providers: Vec<Provider>,
    positions: HashMap<String, usize>,
    deferred: VecDeque<Provider>,
    untyped: Vec<Untyped>,
}

impl<'p> Registering<'p> {
    fn new(project: &'p Project) -> Self {
        return Self {
            classes: Classes::new(project),
            providers: Vec::new(),
            positions: HashMap::new(),
            deferred: VecDeque::new(),
            untyped: Vec::new(),
        };
    }

    fn register(&mut self, class: &str, condition: Condition) -> Result<(), IndexError> {
        let class = class.trim_start_matches(NAMESPACE_SEPARATOR);
        let wanted = key(class);
        if let Some(position) = self.positions.get(&wanted).copied() {
            let Some(registered) = self.providers.get_mut(position) else {
                return Ok(());
            };
            let upgraded = either(registered.condition, condition);
            if upgraded == registered.condition {
                return Ok(());
            }
            registered.condition = upgraded;
        } else {
            self.positions.insert(wanted, self.providers.len());
            self.providers.push(Provider {
                class: class.to_owned(),
                condition,
            });
        }
        return self.run(
            &Running {
                runtime: class,
                condition,
                timing: Timing::Immediate,
                branches: Branches::Respected,
            },
            REGISTER,
            None,
            &mut BTreeSet::new(),
        );
    }

    fn unevaluable(&mut self, path: &str, line: u32) {
        self.untyped.push(Untyped {
            path: path.to_owned(),
            error: format!(
                "line {line} registers a service provider opcov cannot evaluate, so the bindings it makes are not read"
            ),
        });
    }

    fn registered(
        &mut self,
        given: &Given,
        running: &Running<'_>,
        owner: &Declared,
        line: u32,
    ) -> Result<Option<Vec<String>>, IndexError> {
        return match given {
            Given::Class(class) => Ok(Some(vec![class.clone()])),
            Given::Runtime => Ok(Some(vec![running.runtime.to_owned()])),
            Given::Each(Iterated::Listed(values)) => Ok(Some(values.clone())),
            Given::Each(Iterated::Property(property)) => {
                let values = self.classes.property(running.runtime, property)?;
                if values.is_none() {
                    self.unevaluable(&owner.path, line);
                }
                Ok(values)
            }
            Given::Unknown => {
                self.unevaluable(&owner.path, line);
                Ok(None)
            }
        };
    }

    fn run(
        &mut self,
        running: &Running<'_>,
        method: &str,
        from: Option<&str>,
        visiting: &mut BTreeSet<(String, String)>,
    ) -> Result<(), IndexError> {
        let start = from.unwrap_or(running.runtime);
        let Some((owner, steps)) = self.classes.method(start, method)? else {
            return Ok(());
        };
        if !visiting.insert((key(&owner.name), method.to_owned())) {
            return Ok(());
        }
        for step in &steps {
            match step {
                Step::Register {
                    given,
                    condition,
                    timing,
                    line,
                } => {
                    let condition = match running.branches {
                        Branches::Respected => both(running.condition, *condition),
                        Branches::Idempotent => running.condition,
                    };
                    let Some(classes) = self.registered(given, running, &owner, *line)? else {
                        continue;
                    };
                    for class in classes {
                        match (running.timing, *timing) {
                            (Timing::Immediate, Timing::Immediate) => {
                                self.register(&class, condition)?;
                            }
                            _ => self.deferred.push_back(Provider { class, condition }),
                        }
                    }
                }
                Step::Call {
                    dispatch,
                    method: called,
                    condition,
                    timing,
                } => {
                    let from = match dispatch {
                        Dispatch::Virtual => None,
                        Dispatch::Own => Some(owner.name.clone()),
                        Dispatch::Parent => match owner.parent.clone() {
                            Some(parent) => Some(parent),
                            None => continue,
                        },
                    };
                    let nested = Running {
                        runtime: running.runtime,
                        condition: match running.branches {
                            Branches::Respected => both(running.condition, *condition),
                            Branches::Idempotent => running.condition,
                        },
                        timing: match (running.timing, *timing) {
                            (Timing::Immediate, Timing::Immediate) => Timing::Immediate,
                            _ => Timing::Booting,
                        },
                        branches: running.branches,
                    };
                    self.run(&nested, called, from.as_deref(), visiting)?;
                }
            }
        }
        visiting.remove(&(key(&owner.name), method.to_owned()));
        return Ok(());
    }

    fn boot(&mut self) -> Result<(), IndexError> {
        let mut booted = 0_usize;
        loop {
            if let Some(next) = self.deferred.pop_front() {
                self.register(&next.class, next.condition)?;
                continue;
            }
            let Some(provider) = self.providers.get(booted).cloned() else {
                return Ok(());
            };
            booted = booted.saturating_add(1);
            self.run(
                &Running {
                    runtime: &provider.class,
                    condition: provider.condition,
                    timing: Timing::Immediate,
                    branches: Branches::Respected,
                },
                BOOT,
                None,
                &mut BTreeSet::new(),
            )?;
        }
    }

    fn finish(mut self) -> Result<RegisteredProviders, IndexError> {
        let mut executed: BTreeMap<String, Condition> = BTreeMap::new();
        let mut files = BTreeSet::new();
        for provider in self.providers.clone() {
            for declared in self.classes.executed(&provider.class)? {
                executed
                    .entry(key(&declared.name))
                    .and_modify(|condition| *condition = either(*condition, provider.condition))
                    .or_insert(provider.condition);
                files.insert(declared.file);
            }
        }
        let loaded = files
            .iter()
            .filter_map(|path| return self.classes.parsed.remove(path))
            .collect();
        return Ok(RegisteredProviders {
            providers: self.providers,
            executed,
            files,
            loaded,
            untyped: self.untyped,
            events: None,
        });
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Root {
    Configure,
    Builder,
}

#[derive(Debug, Clone)]
enum Passed {
    Nothing,
    Listed(Vec<String>),
    Unknown,
}

#[derive(Debug, Clone)]
struct Chained {
    offset: u32,
    method: String,
    providers: Passed,
    line: u32,
}

#[derive(Default)]
struct Chain {
    calls: Vec<Chained>,
    in_configure: bool,
    in_application: bool,
}

struct ChainReader<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
    lines: &'c Lines,
    root: Root,
}

fn configures(names: &ResolvedNames<'_>, call: &StaticMethodCall<'_>) -> bool {
    return matches!(&call.method, ClassLikeMemberSelector::Identifier(method) if method.value.eq_ignore_ascii_case(CONFIGURE.as_bytes()))
        && matches!(call.class, Expression::Identifier(class) if names.get(class).eq_ignore_ascii_case(APPLICATION.as_bytes()));
}

const fn chain_root<'e, 'arena>(expression: &'e Expression<'arena>) -> &'e Expression<'arena> {
    let mut current = expression.unparenthesized();
    while let Expression::Call(Call::Method(call)) = current {
        current = call.object.unparenthesized();
    }
    return current;
}

impl ChainReader<'_, '_> {
    fn roots_chain(&self, root: &Expression<'_>, chain: &Chain) -> bool {
        return match (self.root, root) {
            (Root::Configure, Expression::Call(Call::StaticMethod(call))) => {
                configures(self.names, call)
            }
            (Root::Builder, Expression::Instantiation(_)) => {
                chain.in_application && chain.in_configure
            }
            _ => false,
        };
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Chain> for ChainReader<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, chain: &mut Chain) {
        chain.in_application = self
            .names
            .get(&class.name)
            .eq_ignore_ascii_case(APPLICATION.as_bytes());
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, chain: &mut Chain) {
        chain.in_application = false;
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, chain: &mut Chain) {
        chain.in_configure = method.name.value.eq_ignore_ascii_case(CONFIGURE.as_bytes());
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, chain: &mut Chain) {
        chain.in_configure = false;
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, chain: &mut Chain) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        if !self.roots_chain(chain_root(call.object), chain) {
            return;
        }
        let providers = if method.value.eq_ignore_ascii_case(WITH_PROVIDERS) {
            argument(&call.argument_list, 0, "providers").map_or(
                Passed::Listed(Vec::new()),
                |providers| {
                    return listed(self.names, providers).map_or(Passed::Unknown, Passed::Listed);
                },
            )
        } else {
            Passed::Nothing
        };
        chain.calls.push(Chained {
            offset: method.span.start.offset,
            method: text(method.value).to_ascii_lowercase(),
            providers,
            line: self.lines.line(method.span.start.offset),
        });
    }
}

fn chained(file: &File, root: Root) -> Vec<Chained> {
    return parsed(file, |program, names| {
        let lines = Lines::of(file.contents.as_ref());
        let mut chain = Chain::default();
        ChainReader {
            names,
            lines: &lines,
            root,
        }
        .walk_program(program, &mut chain);
        chain.calls.sort_by_key(|call| return call.offset);
        return chain.calls;
    });
}

#[derive(Default)]
struct DefaultsReader {
    found: Option<Vec<String>>,
    in_constructor: bool,
}

struct DefaultsWalker<'d, 'arena> {
    names: &'d ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, DefaultsReader> for DefaultsWalker<'_, 'arena> {
    fn walk_in_method(&self, method: &'ast Method<'arena>, reader: &mut DefaultsReader) {
        reader.in_constructor = method
            .name
            .value
            .eq_ignore_ascii_case(CONSTRUCTOR.as_bytes());
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, reader: &mut DefaultsReader) {
        reader.in_constructor = false;
    }

    fn walk_in_array(&self, array: &'ast Array<'arena>, reader: &mut DefaultsReader) {
        if reader.in_constructor && reader.found.is_none() {
            reader.found = values(self.names, array.elements.as_slice());
        }
    }
}

fn default_providers(project: &Project) -> Result<Vec<String>, IndexError> {
    let Some(path) = project.class_file(DEFAULT_PROVIDERS) else {
        return Ok(Vec::new());
    };
    let file = load(project, &path)?;
    return Ok(parsed(&file, |program, names| {
        let mut reader = DefaultsReader::default();
        DefaultsWalker { names }.walk_program(program, &mut reader);
        return reader.found.unwrap_or_default();
    }));
}

struct ConfigReader<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
    defaults: &'c [String],
}

fn pairs(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> Option<Vec<(String, String)>> {
    return elements(expression)?
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::KeyValue(pair) => Some((
                    class_or_string(names, pair.key)?,
                    class_or_string(names, pair.value)?,
                )),
                ArrayElement::Value(_) | ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {
                    None
                }
            };
        })
        .collect();
}

impl ConfigReader<'_, '_> {
    fn providers(&self, expression: &Expression<'_>) -> Option<Vec<String>> {
        if let Some(values) = listed(self.names, expression) {
            return Some(values);
        }
        let Expression::Call(Call::Method(call)) = expression.unparenthesized() else {
            return None;
        };
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return None;
        };
        if !method.value.eq_ignore_ascii_case(TO_ARRAY) {
            return None;
        }
        return self.collection(call.object);
    }

    fn collection(&self, expression: &Expression<'_>) -> Option<Vec<String>> {
        return match expression.unparenthesized() {
            Expression::Call(Call::StaticMethod(call)) => {
                let named = matches!(&call.method, ClassLikeMemberSelector::Identifier(method) if method.value.eq_ignore_ascii_case(DEFAULTS));
                let provider = matches!(call.class, Expression::Identifier(class) if self.names.get(class).eq_ignore_ascii_case(SERVICE_PROVIDER));
                (named && provider).then(|| return self.defaults.to_vec())
            }
            Expression::Instantiation(instantiation) => {
                let Expression::Identifier(class) = instantiation.class else {
                    return None;
                };
                if !self
                    .names
                    .get(class)
                    .eq_ignore_ascii_case(DEFAULT_PROVIDERS.as_bytes())
                {
                    return None;
                }
                let given = match instantiation
                    .argument_list
                    .as_ref()
                    .and_then(|list| return argument(list, 0, "providers"))
                {
                    Some(providers) => listed(self.names, providers)?,
                    None => Vec::new(),
                };
                Some(if given.is_empty() {
                    self.defaults.to_vec()
                } else {
                    given
                })
            }
            Expression::Call(Call::Method(call)) => {
                let ClassLikeMemberSelector::Identifier(method) = &call.method else {
                    return None;
                };
                let mut current = self.collection(call.object)?;
                if method.value.eq_ignore_ascii_case(MERGE) {
                    current.extend(listed(
                        self.names,
                        argument(&call.argument_list, 0, "providers")?,
                    )?);
                } else if method.value.eq_ignore_ascii_case(REPLACE) {
                    for (from, to) in pairs(
                        self.names,
                        argument(&call.argument_list, 0, "replacements")?,
                    )? {
                        if let Some(found) =
                            current.iter_mut().find(|current| return **current == from)
                        {
                            *found = to;
                        }
                    }
                } else if method.value.eq_ignore_ascii_case(EXCEPT) {
                    let removed =
                        listed(self.names, argument(&call.argument_list, 0, "providers")?)?;
                    current.retain(|current| return !removed.contains(current));
                } else {
                    return None;
                }
                Some(current)
            }
            _ => None,
        };
    }
}

fn configured_in(
    project: &Project,
    path: &Path,
    defaults: &[String],
    untyped: &mut Vec<Untyped>,
) -> Result<Option<Vec<String>>, IndexError> {
    let Some(file) = optional(project, path)? else {
        return Ok(None);
    };
    let read = parsed(&file, |program, names| {
        let value = returned(program).and_then(|config| return keyed(config, PROVIDERS_KEY))?;
        return Some(ConfigReader { names, defaults }.providers(value));
    });
    return Ok(read.map(|providers| {
        return providers.unwrap_or_else(|| {
            untyped.push(Untyped {
                path: file_path(&file),
                error: String::from(
                    "the providers entry is a value opcov cannot evaluate, so the service providers it lists are not read",
                ),
            });
            return Vec::new();
        });
    }));
}

const FRAMEWORK_LEVELS: usize = 4;
const FRAMEWORK_CONFIG_FILE: &str = "config/app.php";

pub(super) fn framework_config(project: &Project) -> Option<PathBuf> {
    let loader = project.class_file(LOAD_CONFIGURATION)?;
    let directory = loader.parent()?;
    return directory
        .ancestors()
        .nth(FRAMEWORK_LEVELS)
        .map(|framework| return framework.join(FRAMEWORK_CONFIG_FILE));
}

fn bootstrap_providers(
    project: &Project,
    path: &Path,
    untyped: &mut Vec<Untyped>,
) -> Result<Vec<String>, IndexError> {
    let Some(file) = optional(project, path)? else {
        return Ok(Vec::new());
    };
    let listed = parsed(&file, |program, names| {
        return returned(program).and_then(|value| return listed(names, value));
    });
    let Some(listed) = listed else {
        untyped.push(Untyped {
            path: file_path(&file),
            error: String::from(
                "it returns a value opcov cannot evaluate, so the service providers it lists are not read",
            ),
        });
        return Ok(Vec::new());
    };
    return Ok(listed
        .into_iter()
        .filter(|provider| return project.class_file(provider).is_some())
        .collect());
}

fn json(
    project: &Project,
    path: &Path,
    untyped: &mut Vec<Untyped>,
) -> Result<Option<serde_json::Value>, IndexError> {
    let Some(file) = optional(project, path)? else {
        return Ok(None);
    };
    return Ok(match serde_json::from_slice(file.contents.as_ref()) {
        Ok(value) => Some(value),
        Err(error) => {
            untyped.push(Untyped {
                path: file_path(&file),
                error: format!(
                    "it is not valid JSON ({error}), so the service providers packages declare in it are not read"
                ),
            });
            None
        }
    });
}

fn laravel_extra(value: &serde_json::Value) -> Option<&serde_json::Value> {
    return value.get(EXTRA)?.get(LARAVEL);
}

fn strings(value: Option<&serde_json::Value>) -> Vec<String> {
    return match value {
        Some(serde_json::Value::String(single)) => vec![single.clone()],
        Some(serde_json::Value::Array(values)) => values
            .iter()
            .filter_map(|value| return value.as_str().map(str::to_owned))
            .collect(),
        _ => Vec::new(),
    };
}

pub(super) struct Discovery {
    pub(super) configurations: Vec<serde_json::Value>,
    pub(super) invalid: Vec<Untyped>,
}

fn exported(expression: &Expression<'_>) -> Option<serde_json::Value> {
    if let Some(text) = string_literal(expression) {
        return Some(serde_json::Value::String(text));
    }
    let elements = elements(expression)?;
    let pairs: Vec<(Option<String>, serde_json::Value)> = elements
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::KeyValue(pair) => {
                    Some((string_literal(pair.key), exported(pair.value)?))
                }
                ArrayElement::Value(value) => Some((None, exported(value.value)?)),
                ArrayElement::Variadic(_) | ArrayElement::Missing(_) => None,
            };
        })
        .collect::<Option<_>>()?;
    if pairs.iter().any(|(key, _)| return key.is_some()) {
        return Some(serde_json::Value::Object(
            pairs
                .into_iter()
                .map(|(key, value)| return (key.unwrap_or_default(), value))
                .collect(),
        ));
    }
    return Some(serde_json::Value::Array(
        pairs.into_iter().map(|(_, value)| return value).collect(),
    ));
}

fn cached_packages(
    project: &Project,
    path: &Path,
    invalid: &mut Vec<Untyped>,
) -> Result<Option<Vec<serde_json::Value>>, IndexError> {
    let Some(file) = optional(project, path)? else {
        return Ok(None);
    };
    let read = parsed(&file, |program, _| {
        return elements(returned(program)?)?
            .iter()
            .map(|element| {
                return match element {
                    ArrayElement::KeyValue(pair) => exported(pair.value),
                    ArrayElement::Value(_)
                    | ArrayElement::Variadic(_)
                    | ArrayElement::Missing(_) => None,
                };
            })
            .collect::<Option<Vec<_>>>();
    });
    return Ok(Some(read.unwrap_or_else(|| {
        invalid.push(Untyped {
            path: file_path(&file),
            error: String::from(
                "it returns a value opcov cannot evaluate, so the service providers and aliases packages declare are not read",
            ),
        });
        return Vec::new();
    })));
}

pub(super) fn discovered(
    project: &Project,
    application: &Application,
) -> Result<Discovery, IndexError> {
    let mut invalid = Vec::new();
    if let Some(configurations) = cached_packages(
        project,
        &application.bootstrap().join(PACKAGES_CACHE),
        &mut invalid,
    )? {
        return Ok(Discovery {
            configurations,
            invalid,
        });
    }
    let Some(installed) = json(project, &project.installed(), &mut invalid)? else {
        return Ok(Discovery {
            configurations: Vec::new(),
            invalid,
        });
    };
    let packages: &[serde_json::Value] = installed
        .get(PACKAGES)
        .unwrap_or(&installed)
        .as_array()
        .map_or(&[], Vec::as_slice);
    let mut ignored: Vec<String> =
        json(project, &project.root().join(ROOT_MANIFEST), &mut invalid)?
            .as_ref()
            .and_then(laravel_extra)
            .map_or_else(Vec::new, |laravel| {
                return strings(laravel.get(DONT_DISCOVER));
            });
    let configured: Vec<(String, Option<&serde_json::Value>)> = packages
        .iter()
        .map(|package| {
            let name = package
                .get(NAME)
                .and_then(serde_json::Value::as_str)
                .unwrap_or_default()
                .to_owned();
            return (name, laravel_extra(package));
        })
        .collect();
    for (_, laravel) in &configured {
        ignored.extend(strings(
            laravel.and_then(|laravel| return laravel.get(DONT_DISCOVER)),
        ));
    }
    let configurations = if ignored.iter().any(|ignored| return ignored == IGNORE_ALL) {
        Vec::new()
    } else {
        configured
            .into_iter()
            .filter(|(name, _)| return !ignored.contains(name))
            .filter_map(|(_, laravel)| return laravel.cloned())
            .collect()
    };
    return Ok(Discovery {
        configurations,
        invalid,
    });
}

fn package_providers(
    project: &Project,
    application: &Application,
    untyped: &mut Vec<Untyped>,
) -> Result<Vec<String>, IndexError> {
    let discovery = discovered(project, application)?;
    untyped.extend(discovery.invalid);
    return Ok(discovery
        .configurations
        .iter()
        .flat_map(|laravel| return strings(laravel.get(PROVIDERS_KEY)))
        .filter(|provider| return !provider.is_empty())
        .collect());
}

struct Wiring {
    builder: Vec<String>,
    merged: Vec<String>,
}

fn wiring(project: &Project, untyped: &mut Vec<Untyped>) -> Result<Option<Wiring>, IndexError> {
    let Some(bootstrap) = optional(project, &project.root().join(BOOTSTRAP))? else {
        return Ok(None);
    };
    let calls = chained(&bootstrap, Root::Configure);
    let configures = parsed(&bootstrap, |program, names| {
        let mut finder = ConfigureFinder::default();
        ConfigureWalker { names }.walk_program(program, &mut finder);
        return finder.found;
    });
    if !configures {
        return Ok(None);
    }
    let mut builder = match project.class_file(APPLICATION) {
        Some(path) => chained(&load(project, &path)?, Root::Builder)
            .into_iter()
            .map(|call| return call.method)
            .collect(),
        None => Vec::new(),
    };
    let mut merged = Vec::new();
    for call in calls {
        match call.providers {
            Passed::Listed(providers) => merged.extend(providers),
            Passed::Unknown => untyped.push(Untyped {
                path: BOOTSTRAP.to_owned(),
                error: format!(
                    "line {} passes service providers opcov cannot evaluate, so the providers it registers are not read",
                    call.line
                ),
            }),
            Passed::Nothing => {}
        }
        builder.push(call.method);
    }
    return Ok(Some(Wiring { builder, merged }));
}

#[derive(Default)]
struct ConfigureFinder {
    found: bool,
}

struct ConfigureWalker<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, ConfigureFinder> for ConfigureWalker<'_, 'arena> {
    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        finder: &mut ConfigureFinder,
    ) {
        finder.found |= configures(self.names, call);
    }
}

fn cached_config(
    project: &Project,
    application: &Application,
    untyped: &mut Vec<Untyped>,
) -> Result<Option<Vec<String>>, IndexError> {
    let Some(file) = optional(project, &application.bootstrap().join(CONFIG_CACHE))? else {
        return Ok(None);
    };
    let read = parsed(&file, |program, _| {
        let app = keyed(returned(program)?, APP_KEY)?;
        return keyed(app, PROVIDERS_KEY).map_or(Some(Vec::new()), |providers| {
            return exported(providers)
                .filter(serde_json::Value::is_array)
                .map(|providers| return strings(Some(&providers)));
        });
    });
    return Ok(Some(read.unwrap_or_else(|| {
        untyped.push(Untyped {
            path: file_path(&file),
            error: String::from(
                "the cached app.providers is a value opcov cannot evaluate, so the service providers it lists are not read",
            ),
        });
        return Vec::new();
    })));
}

fn configured(
    project: &Project,
    application: &Application,
    merged: Vec<String>,
    untyped: &mut Vec<Untyped>,
) -> Result<Vec<String>, IndexError> {
    let providers = match cached_config(project, application, untyped)? {
        Some(cached) => cached,
        None => merged_providers(project, application, merged, untyped)?,
    };
    let (mut ordered, others): (Vec<String>, Vec<String>) = providers
        .into_iter()
        .partition(|provider| return provider.starts_with(FRAMEWORK_NAMESPACE));
    ordered.extend(package_providers(project, application, untyped)?);
    ordered.extend(others);
    return Ok(ordered);
}

fn merged_providers(
    project: &Project,
    application: &Application,
    merged: Vec<String>,
    untyped: &mut Vec<Untyped>,
) -> Result<Vec<String>, IndexError> {
    let defaults = default_providers(project)?;
    let own = configured_in(
        project,
        &application.config().join(APP_CONFIG),
        &defaults,
        untyped,
    )?;
    let base = match (&own, framework_config(project)) {
        (None, Some(path)) => configured_in(project, &path, &defaults, untyped)?,
        _ => None,
    };
    let mut providers = own.or(base).unwrap_or(defaults);
    providers.extend(merged);
    if let Some(path) = application.providers() {
        providers.extend(bootstrap_providers(project, path, untyped)?);
    }
    return Ok(providers);
}

const ALWAYS: Running<'static> = Running {
    runtime: APPLICATION,
    condition: Condition::Always,
    timing: Timing::Immediate,
    branches: Branches::Respected,
};

pub(super) fn registered(
    project: &Project,
    application: Option<&Application>,
) -> Result<RegisteredProviders, IndexError> {
    let Some(application) = application else {
        return Ok(RegisteredProviders::default());
    };
    let mut registering = Registering::new(project);
    registering.run(&ALWAYS, BASE_PROVIDERS, None, &mut BTreeSet::new())?;
    let wiring = wiring(project, &mut registering.untyped)?;
    let merged = match wiring {
        Some(wiring) => {
            for method in &wiring.builder {
                registering.run(
                    &Running {
                        runtime: APPLICATION_BUILDER,
                        branches: Branches::Idempotent,
                        ..ALWAYS
                    },
                    method,
                    None,
                    &mut BTreeSet::new(),
                )?;
            }
            wiring.merged
        }
        None => Vec::new(),
    };
    for provider in configured(project, application, merged, &mut registering.untyped)? {
        registering.register(&provider, Condition::Always)?;
    }
    registering.boot()?;
    let mut registered = registering.finish()?;
    registered.events = cached_events(project, application)?;
    return Ok(registered);
}

fn cached_events(project: &Project, application: &Application) -> Result<Option<File>, IndexError> {
    return match load(project, &application.bootstrap().join(CACHED_EVENTS)) {
        Ok(file) => Ok(Some(file)),
        Err(IndexError::Read { error, .. }) if error.kind() == std::io::ErrorKind::NotFound => {
            Ok(None)
        }
        Err(error) => Err(error),
    };
}
