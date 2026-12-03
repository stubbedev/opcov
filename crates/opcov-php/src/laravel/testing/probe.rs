use std::collections::{BTreeMap, BTreeSet};

use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, AnonymousClass, Argument, ArgumentList, ArrayElement, ArrowFunction, Assignment,
    AssignmentOperator, BinaryOperator, Call, Class, ClassLikeMemberSelector, Closure,
    CompositeString, DirectVariable, Enum, Expression, FunctionCall, FunctionLikeParameterList,
    Interface, Method, MethodCall, Program, PropertyAccess, StaticMethodCall, StringPart, Trait,
    Variable,
};
use mago_syntax::walker::Walker;

use super::{ALTERNATIVES, Called, Mocked, Named, Probe, Sender, Uri, pest, verb_of};
use crate::sites::{ClassReference, FirstArgument, Link, Located, Receiver, Site};
use crate::syntax::{argument_value, callable_pair, class_or_string, is_this, string_literal};

const MOCKERY: &[u8] = b"Mockery";
const URL_FACADE: &[u8] = b"Illuminate\\Support\\Facades\\URL";
const URL_ALIAS: &[u8] = b"URL";
const EXPECTATIONS: [&str; 6] = [
    "shouldreceive",
    "shouldnotreceive",
    "allows",
    "expects",
    "shouldhavereceived",
    "shouldnothavereceived",
];
const FIRST_ONLY: [&str; 3] = ["expects", "shouldhavereceived", "shouldnothavereceived"];
const FACADE_EXPECTATIONS: [&str; 2] = ["shouldreceive", "expects"];
const FACADE_MOCKS: [&str; 2] = ["partialmock", "spy"];
const MOCKERY_MOCKS: [&str; 4] = ["mock", "spy", "namedmock", "instancemock"];
const CONTAINER_MOCKS: [&str; 3] = ["mock", "partialmock", "spy"];
const STAYS_MOCK: [&str; 15] = [
    "makepartial",
    "shouldignoremissing",
    "shouldallowmockingprotectedmethods",
    "shouldallowmockingmethod",
    "shoulddefermissing",
    "onlymethods",
    "addmethods",
    "disableoriginalconstructor",
    "enableoriginalconstructor",
    "disableoriginalclone",
    "disableargumentcloning",
    "setconstructorargs",
    "setmockclassname",
    "getmock",
    "disableautoreturnvaluegeneration",
];
const PHPUNIT_MOCKS: [&str; 5] = [
    "createmock",
    "createstub",
    "createpartialmock",
    "createconfiguredmock",
    "getmockbuilder",
];
const LISTED_METHODS: [&str; 2] = ["createpartialmock", "onlymethods"];
const PHPUNIT_METHOD: &str = "method";
const PHPUNIT_EXPECTS: &str = "expects";
const PEST_HOOKS: [&str; 5] = ["test", "it", "describe", "beforeeach", "aftereach"];
const PEST_TEST: &str = "test";
const INSTANCE: &str = "instance";

#[derive(Debug, Clone)]
enum Bound {
    Mock(Mocked),
    Uri(Uri),
}

struct Frame {
    class: Option<String>,
    in_trait: bool,
    properties: BTreeMap<String, Vec<Bound>>,
}

#[derive(Default)]
struct Read {
    variables: BTreeSet<Vec<u8>>,
    properties: BTreeSet<String>,
}

impl Read {
    fn reads(&self, target: &Expression<'_>) -> bool {
        if let Expression::Variable(Variable::Direct(variable)) = target {
            return self.variables.contains(variable.name);
        }
        return property_of(target)
            .is_some_and(|property| return self.properties.contains(&property));
    }

    fn add(&mut self, expression: &Expression<'_>) -> bool {
        let before = self.variables.len().saturating_add(self.properties.len());
        Reader.walk_expression(expression, self);
        return self.variables.len().saturating_add(self.properties.len()) != before;
    }
}

struct Reader;

impl<'ast, 'arena> Walker<'ast, 'arena, Read> for Reader {
    fn walk_in_direct_variable(&self, variable: &'ast DirectVariable<'arena>, read: &mut Read) {
        read.variables.insert(variable.name.to_vec());
    }

    fn walk_in_property_access(&self, access: &'ast PropertyAccess<'arena>, read: &mut Read) {
        if !is_this(access.object) {
            return;
        }
        if let ClassLikeMemberSelector::Identifier(property) = &access.property {
            read.properties
                .insert(String::from_utf8_lossy(property.value).into_owned());
        }
    }
}

#[derive(Default)]
struct Sending<'ast, 'arena> {
    uris: Vec<&'ast Expression<'arena>>,
    assignments: Vec<(&'ast Expression<'arena>, &'ast Expression<'arena>)>,
}

impl Sending<'_, '_> {
    fn read(&self) -> Read {
        let mut read = Read::default();
        for uri in &self.uris {
            read.add(uri);
        }
        let mut changed = true;
        while changed {
            changed = false;
            for (target, value) in &self.assignments {
                if read.reads(target) {
                    changed |= read.add(value);
                }
            }
        }
        return read;
    }
}

#[derive(Default)]
struct Probing {
    read: Read,
    found: Vec<Located>,
    owners: Vec<usize>,
    frames: Vec<Frame>,
    scopes: Vec<BTreeMap<Vec<u8>, Vec<Bound>>>,
    callbacks: Vec<(u32, Mocked)>,
    pest_callbacks: Vec<(u32, String)>,
    pest: Vec<Option<String>>,
}

impl Probing {
    fn leave_scope(&mut self) {
        self.scopes.pop();
        self.pest.pop();
    }

    fn push(&mut self, probe: Probe, offset: u32) {
        let (class, in_trait) = self.frames.last().map_or((None, false), |frame| {
            return (frame.class.clone(), frame.in_trait);
        });
        self.found.push(Located {
            site: Site::Tested(probe),
            offset,
            class,
            in_trait,
        });
        self.owners.push(self.frames.len());
    }

    fn bindings(&self, variable: &[u8]) -> &[Bound] {
        return self
            .scopes
            .last()
            .and_then(|scope| return scope.get(variable))
            .map_or(&[], Vec::as_slice);
    }

    fn property(&self, name: &str) -> &[Bound] {
        return self
            .frames
            .last()
            .and_then(|frame| return frame.properties.get(name))
            .map_or(&[], Vec::as_slice);
    }

    fn enter_frame(&mut self, class: Option<String>, in_trait: bool) {
        self.frames.push(Frame {
            class,
            in_trait,
            properties: BTreeMap::new(),
        });
    }

    fn leave_frame(&mut self) {
        let depth = self.frames.len();
        let Some(frame) = self.frames.pop() else {
            return;
        };
        for (located, owner) in self.found.iter_mut().zip(&self.owners) {
            if *owner != depth {
                continue;
            }
            if let Site::Tested(probe) = &mut located.site {
                patch(probe, &frame.properties);
            }
        }
    }

    fn enter_scope(
        &mut self,
        inherited: BTreeMap<Vec<u8>, Vec<Bound>>,
        offset: u32,
        parameters: &FunctionLikeParameterList<'_>,
    ) {
        let mut scope = inherited;
        let bound = self
            .pest_callbacks
            .iter()
            .rposition(|(at, _)| return *at == offset)
            .map(|position| return self.pest_callbacks.remove(position).1)
            .or_else(|| return self.pest.last().cloned().flatten());
        self.pest.push(bound);
        if let Some(position) = self
            .callbacks
            .iter()
            .rposition(|(at, _)| return *at == offset)
        {
            let (_, mocked) = self.callbacks.remove(position);
            if let Some(parameter) = parameters.parameters.first() {
                scope.insert(parameter.variable.name.to_vec(), vec![Bound::Mock(mocked)]);
            }
        }
        self.scopes.push(scope);
    }
}

fn patch_uri(uri: &mut Uri, properties: &BTreeMap<String, Vec<Bound>>) {
    match uri {
        Uri::Property(name, _) => {
            let assigned: Vec<Uri> = properties
                .get(name.as_str())
                .into_iter()
                .flatten()
                .filter_map(|bound| {
                    return match bound {
                        Bound::Uri(uri) => Some(uri.clone()),
                        Bound::Mock(_) => None,
                    };
                })
                .collect();
            if !assigned.is_empty() {
                *uri = Uri::Alternatives(assigned);
            }
        }
        Uri::Pieces(parts) | Uri::Alternatives(parts) => {
            for part in parts {
                patch_uri(part, properties);
            }
        }
        Uri::Literal(_) | Uri::Text(_) | Uri::Route(_) | Uri::Action(_) => {}
    }
}

fn patch(probe: &mut Probe, properties: &BTreeMap<String, Vec<Bound>>) {
    match probe {
        Probe::Request { uri, .. } => patch_uri(uri, properties),
        Probe::Expected { mocked, .. } => {
            let Mocked::Property(name) = mocked else {
                return;
            };
            let assigned = properties
                .get(name.as_str())
                .into_iter()
                .flatten()
                .rev()
                .find_map(|bound| {
                    return match bound {
                        Bound::Mock(found) => Some(found.clone()),
                        Bound::Uri(_) => None,
                    };
                });
            if let Some(found) = assigned {
                *mocked = found;
            }
        }
    }
}

fn weight(uri: &Uri) -> usize {
    return match uri {
        Uri::Pieces(parts) | Uri::Alternatives(parts) => parts
            .iter()
            .fold(0, |total, part| return total.saturating_add(weight(part))),
        Uri::Literal(_) | Uri::Text(_) | Uri::Route(_) | Uri::Action(_) | Uri::Property(..) => 1,
    };
}

fn assigned(bindings: &[Bound]) -> Option<Uri> {
    let mut alternatives: BTreeSet<&Uri> = BTreeSet::new();
    let mut total = 0_usize;
    let options = bindings
        .iter()
        .filter_map(|bound| {
            return match bound {
                Bound::Uri(uri) => Some(uri),
                Bound::Mock(_) => None,
            };
        })
        .flat_map(|uri| {
            return match uri {
                Uri::Alternatives(options) => options.as_slice(),
                single => std::slice::from_ref(single),
            };
        });
    for option in options {
        if !alternatives.insert(option) {
            continue;
        }
        total = total.saturating_add(weight(option));
        if total > ALTERNATIVES {
            return None;
        }
    }
    if alternatives.is_empty() {
        return None;
    }
    return Some(Uri::Alternatives(
        alternatives.into_iter().cloned().collect(),
    ));
}

fn sent<'a, 'arena>(
    member: &str,
    arguments: &[&'a Expression<'arena>],
) -> Option<(Option<&'a Expression<'arena>>, &'a Expression<'arena>)> {
    return match verb_of(member)? {
        super::Verb::Fixed(_) => Some((None, arguments.first().copied()?)),
        super::Verb::Argument => Some((arguments.first().copied(), arguments.get(1).copied()?)),
    };
}

fn lower(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).to_ascii_lowercase();
}

fn selector(method: &ClassLikeMemberSelector<'_>) -> Option<String> {
    return match method {
        ClassLikeMemberSelector::Identifier(identifier) => Some(lower(identifier.value)),
        _ => None,
    };
}

fn values<'a, 'arena>(arguments: &'a ArgumentList<'arena>) -> Vec<&'a Expression<'arena>> {
    return arguments
        .arguments
        .iter()
        .filter(|argument| {
            return !matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some());
        })
        .map(argument_value)
        .collect();
}

const fn is_callback(expression: &Expression<'_>) -> bool {
    return matches!(
        expression.unparenthesized(),
        Expression::Closure(_) | Expression::ArrowFunction(_)
    );
}

fn array_elements<'a, 'arena>(
    expression: &'a Expression<'arena>,
) -> Option<&'a [ArrayElement<'arena>]> {
    return match expression.unparenthesized() {
        Expression::Array(array) => Some(array.elements.as_slice()),
        Expression::LegacyArray(array) => Some(array.elements.as_slice()),
        _ => None,
    };
}

fn written(function: &Expression<'_>) -> Option<String> {
    let Expression::Identifier(identifier) = function else {
        return None;
    };
    let name = lower(identifier.value());
    return Some(name.trim_start_matches('\\').to_owned());
}

fn property_of(expression: &Expression<'_>) -> Option<String> {
    let Expression::Access(Access::Property(access)) = expression.unparenthesized() else {
        return None;
    };
    if !is_this(access.object) {
        return None;
    }
    let ClassLikeMemberSelector::Identifier(property) = &access.property else {
        return None;
    };
    return Some(String::from_utf8_lossy(property.value).into_owned());
}

pub(crate) fn probes(names: &ResolvedNames<'_>, program: &Program<'_>, case: &str) -> Vec<Located> {
    let prober = Prober { names, case };
    let mut sending = Sending::default();
    prober.walk_program(program, &mut sending);
    let mut probing = Probing {
        read: sending.read(),
        ..Probing::default()
    };
    probing.scopes.push(BTreeMap::new());
    probing.pest.push(None);
    prober.walk_program(program, &mut probing);
    return probing.found;
}

struct Prober<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
    case: &'n str,
}

impl Prober<'_, '_> {
    fn spelled(&self, expression: &Expression<'_>) -> FirstArgument {
        return FirstArgument {
            span: expression.span(),
            literal: class_or_string(self.names, expression.unparenthesized()),
        };
    }

    fn class_reference(&self, class: &Expression<'_>) -> ClassReference {
        return match class.unparenthesized() {
            Expression::Identifier(identifier) => ClassReference::Named(
                String::from_utf8_lossy(self.names.get(identifier)).into_owned(),
            ),
            Expression::Self_(_) => ClassReference::Own,
            Expression::Static(_) => ClassReference::Late,
            other => ClassReference::Expression {
                span: other.span(),
                prefix: None,
            },
        };
    }

    fn named_class(&self, class: &Expression<'_>, wanted: &[u8]) -> bool {
        let Expression::Identifier(identifier) = class.unparenthesized() else {
            return false;
        };
        return self.names.get(identifier).eq_ignore_ascii_case(wanted);
    }

    fn is_url_facade(&self, class: &Expression<'_>) -> bool {
        return self.named_class(class, URL_FACADE) || self.named_class(class, URL_ALIAS);
    }

    fn called(&self, expression: &Expression<'_>) -> Called {
        if let Some((holder, method)) = callable_pair(expression)
            && let (Some(class), Some(method)) =
                (class_or_string(self.names, holder), string_literal(method))
        {
            return Called::Pair { class, method };
        }
        return Called::Text(self.spelled(expression));
    }

    fn generated(
        &self,
        method: &str,
        arguments: &ArgumentList<'_>,
        probing: &Probing,
    ) -> Option<Uri> {
        let first = values(arguments).first().copied();
        return match method {
            "route" => first.map(|name| return Uri::Route(self.spelled(name))),
            "action" => first.map(|action| return Uri::Action(self.called(action))),
            "url" | "to" => first.map(|path| return self.uri(path, probing)),
            _ => None,
        };
    }

    fn uri(&self, expression: &Expression<'_>, probing: &Probing) -> Uri {
        let expression = expression.unparenthesized();
        if let Some(literal) = string_literal(expression) {
            return Uri::Literal(literal);
        }
        if let Some(property) = property_of(expression) {
            return Uri::Property(property, expression.span());
        }
        let generated = match expression {
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
            {
                let mut parts = Vec::new();
                for side in [binary.lhs, binary.rhs] {
                    match self.uri(side, probing) {
                        Uri::Pieces(inner) => parts.extend(inner),
                        other => parts.push(other),
                    }
                }
                Some(Uri::Pieces(parts))
            }
            Expression::CompositeString(CompositeString::Interpolated(interpolated)) => {
                Some(Uri::Pieces(
                    interpolated
                        .parts
                        .iter()
                        .map(|part| {
                            return match part {
                                StringPart::Literal(literal) => {
                                    Uri::Literal(literal.value.map_or_else(String::new, |value| {
                                        return String::from_utf8_lossy(value).into_owned();
                                    }))
                                }
                                StringPart::Expression(inner) => Uri::Text(inner.span()),
                                StringPart::BracedExpression(braced) => {
                                    Uri::Text(braced.expression.span())
                                }
                            };
                        })
                        .collect(),
                ))
            }
            Expression::Call(Call::Function(FunctionCall {
                function,
                argument_list,
            })) => written(function)
                .and_then(|name| return self.generated(&name, argument_list, probing)),
            Expression::Call(Call::StaticMethod(StaticMethodCall {
                class,
                method,
                argument_list,
                ..
            })) if self.is_url_facade(class) => selector(method)
                .and_then(|method| return self.generated(&method, argument_list, probing)),
            Expression::Call(Call::Method(MethodCall {
                object,
                method,
                argument_list,
                ..
            })) if matches!(object.unparenthesized(), Expression::Call(Call::Function(call)) if written(call.function).as_deref() == Some("url") && call.argument_list.arguments.is_empty()) => {
                selector(method)
                    .and_then(|method| return self.generated(&method, argument_list, probing))
            }
            Expression::Variable(Variable::Direct(variable)) => {
                assigned(probing.bindings(variable.name))
            }
            _ => None,
        };
        return generated.unwrap_or_else(|| return Uri::Text(expression.span()));
    }

    fn targets(&self, arguments: &[&Expression<'_>]) -> Vec<FirstArgument> {
        return arguments
            .iter()
            .filter(|argument| return !is_callback(argument) && array_elements(argument).is_none())
            .map(|argument| return self.spelled(argument))
            .collect();
    }

    fn keys(elements: &[ArrayElement<'_>]) -> Vec<Named> {
        return elements
            .iter()
            .filter_map(|element| {
                return match element {
                    ArrayElement::KeyValue(pair) => string_literal(pair.key).map(Named::Literal),
                    ArrayElement::Value(_)
                    | ArrayElement::Variadic(_)
                    | ArrayElement::Missing(_) => None,
                };
            })
            .collect();
    }

    fn created(mocked: Mocked, arguments: &[&Expression<'_>], offset: u32, probing: &mut Probing) {
        if arguments.len() >= 2
            && let Some(callback) = arguments.last().filter(|last| return is_callback(last))
        {
            probing.callbacks.push((
                callback.unparenthesized().span().start.offset,
                mocked.clone(),
            ));
        }
        let quick: Vec<Named> = arguments
            .iter()
            .filter_map(|argument| return array_elements(argument))
            .flat_map(|elements| return Self::keys(elements))
            .collect();
        if !quick.is_empty() {
            probing.push(
                Probe::Expected {
                    mocked,
                    names: quick,
                },
                offset,
            );
        }
    }

    fn function_factory<'a, 'arena>(
        &self,
        call: &'a FunctionCall<'arena>,
    ) -> Option<(Mocked, Vec<&'a Expression<'arena>>)> {
        let arguments = values(&call.argument_list);
        let mocked = match written(call.function)?.as_str() {
            "mock" | "spy" => Mocked::Classes(self.targets(&arguments)),
            "namedmock" => Mocked::Classes(self.targets(arguments.get(1..).unwrap_or_default())),
            _ => return None,
        };
        return Some((mocked, arguments));
    }

    fn static_factory<'a, 'arena>(
        &self,
        call: &'a StaticMethodCall<'arena>,
    ) -> Option<(Mocked, Vec<&'a Expression<'arena>>)> {
        let method = selector(&call.method)?;
        let arguments = values(&call.argument_list);
        if self.named_class(call.class, MOCKERY) && MOCKERY_MOCKS.contains(&method.as_str()) {
            let classes = if method == "namedmock" {
                arguments.get(1..).unwrap_or_default()
            } else {
                arguments.as_slice()
            };
            return Some((Mocked::Classes(self.targets(classes)), arguments));
        }
        return (FACADE_MOCKS.contains(&method.as_str()) && arguments.is_empty())
            .then(|| return (Mocked::Facade(self.class_reference(call.class)), arguments));
    }

    fn method_factory<'a, 'arena>(
        &self,
        call: &'a MethodCall<'arena>,
    ) -> Option<(Mocked, Vec<&'a Expression<'arena>>)> {
        let method = selector(&call.method)?;
        let arguments = values(&call.argument_list);
        let factory =
            CONTAINER_MOCKS.contains(&method.as_str()) || PHPUNIT_MOCKS.contains(&method.as_str());
        return (is_this(call.object) && factory).then(|| {
            return (
                Mocked::Classes(self.targets(arguments.get(..1).unwrap_or_default())),
                arguments,
            );
        });
    }

    fn mock_source(&self, expression: &Expression<'_>, probing: &Probing) -> Option<Mocked> {
        let expression = expression.unparenthesized();
        if let Some(property) = property_of(expression) {
            let assigned = probing.property(&property).iter().rev().find_map(|bound| {
                return match bound {
                    Bound::Mock(mocked) => Some(mocked.clone()),
                    Bound::Uri(_) => None,
                };
            });
            return Some(assigned.unwrap_or(Mocked::Property(property)));
        }
        return match expression {
            Expression::Variable(Variable::Direct(variable)) => probing
                .bindings(variable.name)
                .iter()
                .rev()
                .find_map(|bound| {
                    return match bound {
                        Bound::Mock(mocked) => Some(mocked.clone()),
                        Bound::Uri(_) => None,
                    };
                }),
            Expression::Call(Call::StaticMethod(call)) => {
                self.static_factory(call).map(|(mocked, _)| return mocked)
            }
            Expression::Call(Call::Function(call)) => {
                self.function_factory(call).map(|(mocked, _)| return mocked)
            }
            Expression::Call(Call::Method(call)) => {
                if let Some((mocked, _)) = self.method_factory(call) {
                    return Some(mocked);
                }
                let method = selector(&call.method)?;
                if is_this(call.object) && method == INSTANCE {
                    return self.mock_source(values(&call.argument_list).get(1)?, probing);
                }
                if STAYS_MOCK.contains(&method.as_str()) {
                    return self.mock_source(call.object, probing);
                }
                None
            }
            _ => None,
        };
    }

    fn function_names(&self, function: &Expression<'_>) -> Option<(String, String)> {
        let Expression::Identifier(identifier) = function else {
            return None;
        };
        let written = String::from_utf8_lossy(identifier.value())
            .trim_start_matches('\\')
            .to_owned();
        let resolved = String::from_utf8_lossy(self.names.get(identifier)).into_owned();
        return Some((written, resolved));
    }

    fn sender(&self, object: &Expression<'_>, probing: &Probing) -> Sender {
        let mut root = object.unparenthesized();
        while let Expression::Call(Call::Method(call)) = root {
            root = call.object.unparenthesized();
        }
        let pest = |function: String| {
            return Sender::Pest {
                function,
                case: self.case.to_owned(),
            };
        };
        if is_this(root)
            && let Some(Some(function)) = probing.pest.last()
        {
            return pest(function.clone());
        }
        if let Expression::Call(Call::Function(call)) = root
            && let Some((written, resolved)) = self.function_names(call.function)
        {
            if written.eq_ignore_ascii_case(PEST_TEST) && call.argument_list.arguments.is_empty() {
                return pest(written);
            }
            if pest::from_plugin(&resolved) {
                return pest(resolved);
            }
        }
        return Sender::Object(Receiver {
            span: object.span(),
            link: if is_this(object) {
                Link::This
            } else {
                Link::Other
            },
        });
    }

    fn request(
        &self,
        sender: Sender,
        member: &str,
        arguments: &[&Expression<'_>],
        offset: u32,
        probing: &mut Probing,
    ) {
        let Some((verb, uri)) = sent(member, arguments) else {
            return;
        };
        let verb = verb.map(|verb| return self.spelled(verb));
        let uri = self.uri(uri, probing);
        probing.push(
            Probe::Request {
                sender,
                member: member.to_owned(),
                verb,
                uri,
            },
            offset,
        );
    }

    fn listed(
        &self,
        mocked: Mocked,
        methods: Option<&&Expression<'_>>,
        offset: u32,
        probing: &mut Probing,
    ) {
        let Some(elements) = methods.and_then(|methods| return array_elements(methods)) else {
            return;
        };
        let names: Vec<Named> = elements
            .iter()
            .filter_map(|element| {
                return match element {
                    ArrayElement::Value(value) => Some(Named::Spelled(self.spelled(value.value))),
                    ArrayElement::KeyValue(_)
                    | ArrayElement::Variadic(_)
                    | ArrayElement::Missing(_) => None,
                };
            })
            .collect();
        if !names.is_empty() {
            probing.push(Probe::Expected { mocked, names }, offset);
        }
    }

    fn expectation_names(
        method: &str,
        arguments: &[&Expression<'_>],
        spelled: impl Fn(&Expression<'_>) -> FirstArgument,
    ) -> Vec<Named> {
        let taken = if FIRST_ONLY.contains(&method) {
            arguments.get(..1).unwrap_or_default()
        } else {
            arguments
        };
        return taken
            .iter()
            .flat_map(|argument| {
                return array_elements(argument).map_or_else(
                    || return vec![Named::Spelled(spelled(argument))],
                    |elements| return Self::keys(elements),
                );
            })
            .collect();
    }

    fn higher_order(&self, object: &Expression<'_>, probing: &Probing) -> Option<Mocked> {
        return match object.unparenthesized() {
            Expression::Call(Call::Method(MethodCall {
                object,
                method,
                argument_list,
                ..
            })) if argument_list.arguments.is_empty()
                && selector(method)
                    .is_some_and(|method| return EXPECTATIONS.contains(&method.as_str())) =>
            {
                self.mock_source(object, probing)
            }
            Expression::Call(Call::StaticMethod(StaticMethodCall {
                class,
                method,
                argument_list,
                ..
            })) if argument_list.arguments.is_empty()
                && !self.named_class(class, MOCKERY)
                && selector(method).is_some_and(|method| {
                    return FACADE_EXPECTATIONS.contains(&method.as_str());
                }) =>
            {
                Some(Mocked::Facade(self.class_reference(class)))
            }
            _ => None,
        };
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Sending<'ast, 'arena>> for Prober<'_, 'arena> {
    fn walk_in_assignment(
        &self,
        assignment: &'ast Assignment<'arena>,
        sending: &mut Sending<'ast, 'arena>,
    ) {
        if matches!(assignment.operator, AssignmentOperator::Assign(_)) {
            sending.assignments.push((assignment.lhs, assignment.rhs));
        }
    }

    fn walk_in_function_call(
        &self,
        call: &'ast FunctionCall<'arena>,
        sending: &mut Sending<'ast, 'arena>,
    ) {
        let Some((_, resolved)) = self.function_names(call.function) else {
            return;
        };
        if !pest::from_plugin(&resolved) {
            return;
        }
        let member = resolved.rsplit('\\').next().unwrap_or_default();
        if let Some((_, uri)) = sent(member, &values(&call.argument_list)) {
            sending.uris.push(uri);
        }
    }

    fn walk_in_method_call(
        &self,
        call: &'ast MethodCall<'arena>,
        sending: &mut Sending<'ast, 'arena>,
    ) {
        let ClassLikeMemberSelector::Identifier(identifier) = &call.method else {
            return;
        };
        let member = String::from_utf8_lossy(identifier.value);
        if let Some((_, uri)) = sent(&member, &values(&call.argument_list)) {
            sending.uris.push(uri);
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Probing> for Prober<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, probing: &mut Probing) {
        let name = String::from_utf8_lossy(self.names.get(&class.name)).into_owned();
        probing.enter_frame(Some(name), false);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, probing: &mut Probing) {
        probing.leave_frame();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, probing: &mut Probing) {
        let name = String::from_utf8_lossy(self.names.get(&used.name)).into_owned();
        probing.enter_frame(Some(name), true);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, probing: &mut Probing) {
        probing.leave_frame();
    }

    fn walk_in_enum(&self, declared: &'ast Enum<'arena>, probing: &mut Probing) {
        let name = String::from_utf8_lossy(self.names.get(&declared.name)).into_owned();
        probing.enter_frame(Some(name), false);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, probing: &mut Probing) {
        probing.leave_frame();
    }

    fn walk_in_interface(&self, declared: &'ast Interface<'arena>, probing: &mut Probing) {
        let name = String::from_utf8_lossy(self.names.get(&declared.name)).into_owned();
        probing.enter_frame(Some(name), false);
    }

    fn walk_out_interface(&self, _: &'ast Interface<'arena>, probing: &mut Probing) {
        probing.leave_frame();
    }

    fn walk_in_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, probing: &mut Probing) {
        probing.enter_frame(None, false);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, probing: &mut Probing) {
        probing.leave_frame();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, probing: &mut Probing) {
        probing.enter_scope(
            BTreeMap::new(),
            method.span().start.offset,
            &method.parameter_list,
        );
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, probing: &mut Probing) {
        probing.leave_scope();
    }

    fn walk_in_function(
        &self,
        function: &'ast mago_syntax::cst::Function<'arena>,
        probing: &mut Probing,
    ) {
        probing.enter_scope(
            BTreeMap::new(),
            function.span().start.offset,
            &function.parameter_list,
        );
    }

    fn walk_out_function(
        &self,
        _: &'ast mago_syntax::cst::Function<'arena>,
        probing: &mut Probing,
    ) {
        probing.leave_scope();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, probing: &mut Probing) {
        let mut captured = BTreeMap::new();
        for used in closure
            .use_clause
            .iter()
            .flat_map(|clause| return clause.variables.iter())
        {
            let name = used.variable.name.to_vec();
            let bound = probing.bindings(&name).to_vec();
            if !bound.is_empty() {
                captured.insert(name, bound);
            }
        }
        probing.enter_scope(
            captured,
            closure.span().start.offset,
            &closure.parameter_list,
        );
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, probing: &mut Probing) {
        probing.leave_scope();
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, probing: &mut Probing) {
        let inherited = probing.scopes.last().cloned().unwrap_or_default();
        probing.enter_scope(inherited, arrow.span().start.offset, &arrow.parameter_list);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, probing: &mut Probing) {
        probing.leave_scope();
    }

    fn walk_in_assignment(&self, assignment: &'ast Assignment<'arena>, probing: &mut Probing) {
        if !matches!(assignment.operator, AssignmentOperator::Assign(_)) {
            return;
        }
        let bound = match self.mock_source(assignment.rhs, probing) {
            Some(mocked) => Bound::Mock(mocked),
            None if probing.read.reads(assignment.lhs) => {
                Bound::Uri(self.uri(assignment.rhs, probing))
            }
            None => return,
        };
        if let Expression::Variable(Variable::Direct(variable)) = assignment.lhs {
            if let Some(scope) = probing.scopes.last_mut() {
                scope.entry(variable.name.to_vec()).or_default().push(bound);
            }
            return;
        }
        if let (Some(property), Some(frame)) =
            (property_of(assignment.lhs), probing.frames.last_mut())
        {
            frame.properties.entry(property).or_default().push(bound);
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, probing: &mut Probing) {
        let offset = call.span().start.offset;
        if let Some((mocked, arguments)) = self.function_factory(call) {
            Self::created(mocked, &arguments, offset, probing);
            return;
        }
        let Some((written, resolved)) = self.function_names(call.function) else {
            return;
        };
        let arguments = values(&call.argument_list);
        if PEST_HOOKS.contains(&written.to_ascii_lowercase().as_str()) {
            if let Some(callback) = arguments.last().filter(|last| return is_callback(last)) {
                probing
                    .pest_callbacks
                    .push((callback.unparenthesized().span().start.offset, written));
            }
            return;
        }
        if !pest::from_plugin(&resolved) {
            return;
        }
        let member = resolved.rsplit('\\').next().unwrap_or_default().to_owned();
        let sender = Sender::Pest {
            function: resolved,
            case: self.case.to_owned(),
        };
        self.request(sender, &member, &arguments, offset, probing);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        probing: &mut Probing,
    ) {
        let offset = call.span().start.offset;
        let Some(method) = selector(&call.method) else {
            return;
        };
        if self.named_class(call.class, MOCKERY) {
            if let Some((mocked, arguments)) = self.static_factory(call) {
                Self::created(mocked, &arguments, offset, probing);
            }
            return;
        }
        let arguments = values(&call.argument_list);
        if !FACADE_EXPECTATIONS.contains(&method.as_str()) || arguments.is_empty() {
            return;
        }
        let names = Self::expectation_names(&method, &arguments, |argument| {
            return self.spelled(argument);
        });
        probing.push(
            Probe::Expected {
                mocked: Mocked::Facade(self.class_reference(call.class)),
                names,
            },
            offset,
        );
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, probing: &mut Probing) {
        let offset = call.span().start.offset;
        let Some(method) = selector(&call.method) else {
            return;
        };
        let arguments = values(&call.argument_list);
        if let Some(mocked) = self.higher_order(call.object, probing) {
            let name = match &call.method {
                ClassLikeMemberSelector::Identifier(identifier) => {
                    String::from_utf8_lossy(identifier.value).into_owned()
                }
                _ => return,
            };
            probing.push(
                Probe::Expected {
                    mocked,
                    names: vec![Named::Literal(name)],
                },
                offset,
            );
            return;
        }
        if EXPECTATIONS.contains(&method.as_str()) && !arguments.is_empty() {
            if let Some(mocked) = self.mock_source(call.object, probing) {
                let names = Self::expectation_names(&method, &arguments, |argument| {
                    return self.spelled(argument);
                });
                probing.push(Probe::Expected { mocked, names }, offset);
            }
            return;
        }
        if let Some((mocked, factory_arguments)) = self.method_factory(call) {
            if method == "createpartialmock" {
                self.listed(mocked.clone(), factory_arguments.get(1), offset, probing);
            }
            Self::created(mocked, &factory_arguments, offset, probing);
            return;
        }
        if LISTED_METHODS.contains(&method.as_str()) {
            if let Some(mocked) = self.mock_source(call.object, probing) {
                self.listed(mocked, arguments.first(), offset, probing);
            }
            return;
        }
        if method == PHPUNIT_METHOD && !arguments.is_empty() {
            let mocked = match call.object.unparenthesized() {
                Expression::Call(Call::Method(expects))
                    if selector(&expects.method).as_deref() == Some(PHPUNIT_EXPECTS) =>
                {
                    self.mock_source(expects.object, probing)
                }
                other => self.mock_source(other, probing),
            };
            if let Some(mocked) = mocked {
                let names = Self::expectation_names(PHPUNIT_EXPECTS, &arguments, |argument| {
                    return self.spelled(argument);
                });
                probing.push(Probe::Expected { mocked, names }, offset);
                return;
            }
        }
        let Some(member) = (match &call.method {
            ClassLikeMemberSelector::Identifier(identifier) => {
                Some(String::from_utf8_lossy(identifier.value).into_owned())
            }
            _ => None,
        }) else {
            return;
        };
        let sender = self.sender(call.object, probing);
        self.request(sender, &member, &arguments, offset, probing);
    }
}
