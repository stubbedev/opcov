use std::collections::{BTreeMap, HashMap};

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::build_synthetic_name;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::attribute::AttributeMetadata;
use mago_codex::ttype::combiner::CombinerOptions;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{combine_union_types, get_mixed_keyed_array, get_string};
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ArgumentList, ArrayElement, ArrowFunction, Binary, BinaryOperator, Class,
    ClassLikeMemberSelector, Closure, Conditional, DoWhile, Expression, For, Foreach, Function,
    FunctionLikeParameterList, FunctionLikeReturnTypeHint, If, Match, Method, MethodCall, Return,
    StaticMethodCall, Switch, Try, Variable, While,
};
use mago_syntax::walker::Walker;
use mago_word::Word;

use super::bindings::{Bound, Condition, Extender, Produced, Returned, Table, class_union, known};
use super::evaluate::{Evaluator, Found as Evaluated};
use super::providers::RegisteredProviders;
use super::values::{Contextual, Key, Possible, Value, of_type};
use crate::analysis::Context;
use crate::syntax::{Slot, argument_value, class_or_string, hint_classes};
use crate::types::{Classes, Reading, classes_of, literal_strings};

pub(super) const FACADE: &[u8] = b"Illuminate\\Support\\Facades\\Facade";
pub(super) const SERVICE_PROVIDER: &[u8] = b"Illuminate\\Support\\ServiceProvider";
const APPLICATION_BUILDER: &[u8] = b"Illuminate\\Foundation\\Configuration\\ApplicationBuilder";
const BIND_ATTRIBUTE: &[u8] = b"Illuminate\\Container\\Attributes\\Bind";
const BIND_WHEN_ATTRIBUTE: &[u8] = b"Illuminate\\Container\\Attributes\\BindWhen";
const ACCESSOR: &[u8] = b"getFacadeAccessor";
const WILDCARD: &str = "*";
const CLOSURE: &str = "closure";
const APPLICATION_KEY: &str = "app";
const PRIMITIVE: char = '$';
const BINDINGS_PROPERTY: &[u8] = b"$bindings";
const SINGLETONS_PROPERTY: &[u8] = b"$singletons";

#[derive(Debug, Clone, Copy)]
enum Binder {
    Bind(Condition),
    Instance,
}

#[derive(Debug, Clone, Copy)]
enum Giving {
    Value,
    Tagged,
    Config,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Pairs {
    Bindings,
    Singletons,
}

#[derive(Debug, Clone, Copy)]
enum Callback {
    Resolving,
    BeforeResolving,
    Rebinding,
    AttributeResolving,
}

#[derive(Debug, Clone, Copy)]
enum Registers {
    Bind(Binder),
    Extend,
    Alias,
    Tag,
    Handler,
    Callback(Callback),
    Give(Giving),
    Builder(Pairs),
}

const REGISTERS: [(&[u8], Registers); 22] = [
    (b"bind", Registers::Bind(Binder::Bind(Condition::Always))),
    (
        b"singleton",
        Registers::Bind(Binder::Bind(Condition::Always)),
    ),
    (b"scoped", Registers::Bind(Binder::Bind(Condition::Always))),
    (
        b"bindIf",
        Registers::Bind(Binder::Bind(Condition::Conditional)),
    ),
    (
        b"singletonIf",
        Registers::Bind(Binder::Bind(Condition::Conditional)),
    ),
    (
        b"scopedIf",
        Registers::Bind(Binder::Bind(Condition::Conditional)),
    ),
    (b"instance", Registers::Bind(Binder::Instance)),
    (b"extend", Registers::Extend),
    (b"alias", Registers::Alias),
    (b"tag", Registers::Tag),
    (b"whenHasAttribute", Registers::Handler),
    (b"resolving", Registers::Callback(Callback::Resolving)),
    (b"afterResolving", Registers::Callback(Callback::Resolving)),
    (
        b"beforeResolving",
        Registers::Callback(Callback::BeforeResolving),
    ),
    (b"rebinding", Registers::Callback(Callback::Rebinding)),
    (
        b"afterResolvingAttribute",
        Registers::Callback(Callback::AttributeResolving),
    ),
    (b"give", Registers::Give(Giving::Value)),
    (b"giveTagged", Registers::Give(Giving::Tagged)),
    (b"giveConfig", Registers::Give(Giving::Config)),
    (b"withBindings", Registers::Builder(Pairs::Bindings)),
    (b"withSingletons", Registers::Builder(Pairs::Singletons)),
    (
        b"withScopedSingletons",
        Registers::Builder(Pairs::Singletons),
    ),
];

fn named(selector: &ClassLikeMemberSelector<'_>) -> Option<Registers> {
    let ClassLikeMemberSelector::Identifier(identifier) = selector else {
        return None;
    };
    return REGISTERS
        .iter()
        .find(|(name, _)| return identifier.value.eq_ignore_ascii_case(name))
        .map(|(_, registers)| return *registers);
}

pub(super) fn argument<'a, 'arena>(
    list: &'a ArgumentList<'arena>,
    position: usize,
    name: &str,
) -> Option<&'a Expression<'arena>> {
    return list
        .arguments
        .iter()
        .enumerate()
        .find(|(index, argument)| return Slot::of(*index, argument).binds(position, name, false))
        .map(|(_, argument)| return argument_value(argument));
}

const fn range(span: Span) -> (u32, u32) {
    return (span.start.offset, span.end.offset);
}

fn type_of<'a>(
    artifacts: &'a AnalysisArtifacts,
    expression: &Expression<'_>,
) -> Option<&'a TUnion> {
    return artifacts.get_expression_type(&expression.span());
}

fn combined(
    codebase: &CodebaseMetadata,
    unions: impl IntoIterator<Item = TUnion>,
) -> Option<TUnion> {
    return unions.into_iter().reduce(|left, right| {
        return combine_union_types(&left, &right, codebase, CombinerOptions::default());
    });
}

fn texts(possible: &Possible) -> Vec<String> {
    return possible
        .iter()
        .filter_map(|value| {
            return match value {
                Value::Text(text) => Some(text.clone()),
                _ => None,
            };
        })
        .collect();
}

fn listed(union: &TUnion) -> Vec<String> {
    return of_type(union)
        .arrays()
        .flat_map(|entries| return entries.iter())
        .flat_map(|(_, value)| return texts(value))
        .collect();
}

#[derive(Debug, Clone)]
enum Concrete {
    Itself,
    Closure(Span),
    Names(Vec<String>, Option<TUnion>),
    Listed(Vec<String>, TUnion),
    Value(TUnion),
    Unknown,
}

#[derive(Debug, Clone)]
enum Abstracts {
    Names(Vec<String>),
    Hinted(Span),
}

#[derive(Debug, Clone)]
enum Given {
    Concrete(Concrete),
    Tagged(Vec<String>),
    Config,
}

#[derive(Debug, Clone)]
enum Record {
    Bind {
        abstracts: Abstracts,
        concrete: Concrete,
        binder: Binder,
        condition: Condition,
    },
    Extend {
        abstracts: Vec<String>,
        closure: Option<Span>,
        condition: Condition,
    },
    Alias {
        abstracts: Vec<String>,
        aliases: Vec<String>,
    },
    Tag {
        abstracts: Vec<String>,
        tags: Vec<String>,
    },
    Handler {
        attributes: Vec<String>,
        closure: Option<Span>,
    },
    Give {
        consumers: Vec<String>,
        needs: Vec<String>,
        given: Given,
        condition: Condition,
    },
}

#[derive(Debug, Clone)]
struct Yielded {
    union: Option<TUnion>,
    input: bool,
}

#[derive(Debug, Clone, Default)]
struct Body {
    hints: Vec<String>,
    returns: Vec<Yielded>,
}

#[derive(Debug, Clone)]
struct Frame {
    closure: Option<(u32, u32)>,
    input: Option<Vec<u8>>,
}

impl Frame {
    const fn of(closure: Option<(u32, u32)>, input: Option<Vec<u8>>) -> Self {
        return Self { closure, input };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Built {
    builder: Contextual,
    condition: Condition,
}

#[derive(Default)]
pub(super) struct Builders(BTreeMap<(FileId, (u32, u32)), Vec<Built>>);

impl Builders {
    fn add(&mut self, site: (FileId, (u32, u32)), builder: Contextual, condition: Condition) {
        let built = self.0.entry(site).or_default();
        match built
            .iter_mut()
            .find(|known| return known.builder == builder)
        {
            Some(known) if condition == Condition::Always => known.condition = condition,
            Some(_) => {}
            None => built.push(Built { builder, condition }),
        }
    }

    fn at(&self, file: FileId, call: Span) -> &[Built] {
        return self.0.get(&(file, range(call))).map_or(&[], Vec::as_slice);
    }
}

fn origin(
    codebase: &CodebaseMetadata,
    registered: &RegisteredProviders,
    owner: Option<&str>,
) -> Option<bool> {
    let Some(owner) = owner else {
        return Some(false);
    };
    return match registered.executed(owner) {
        Some(Condition::Conditional) => Some(true),
        None if codebase.is_instance_of(owner.as_bytes(), SERVICE_PROVIDER) => None,
        Some(Condition::Always) | None => Some(false),
    };
}

pub(super) fn builders(
    context: &Context<'_>,
    files: &[&File],
    table: &Table,
    registered: &RegisteredProviders,
) -> Builders {
    let evaluated: HashMap<FileId, &File> = files
        .iter()
        .map(|file| return (file.file_id(), *file))
        .collect();
    let evaluator = Evaluator::new(context, &evaluated).resolving(table);
    for file in files {
        evaluator.effects_in(file, |owner| {
            return origin(context.metadata, registered, owner);
        });
    }
    let mut builders = Builders::default();
    for found in evaluator.take() {
        let Evaluated::Give {
            file,
            call,
            builders: values,
            conditional,
        } = found
        else {
            continue;
        };
        let condition = if conditional || values.iter().count() > 1 {
            Condition::Conditional
        } else {
            Condition::Always
        };
        for value in values.iter() {
            if let Value::Builder(builder) = value {
                builders.add((file, call), builder.clone(), condition);
            }
        }
    }
    return builders;
}

#[derive(Debug, Clone, PartialEq)]
pub(super) enum Role {
    Container(TUnion),
    Application,
    Parameters,
    Abstract,
    Subscribed(Vec<String>),
    ExtenderInput(Vec<String>),
    Attribute(Vec<String>),
    Unknown,
}

#[derive(Debug, Clone)]
struct Typing {
    closure: Span,
    roles: Vec<Role>,
}

#[derive(Debug, Clone, PartialEq)]
pub(super) struct Pending {
    closure: Word,
    span: Span,
    roles: Vec<Role>,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(super) struct Typed {
    pub(super) closure: Word,
    pub(super) position: usize,
    pub(super) union: TUnion,
}

impl Role {
    fn union(&self, table: &Table, codebase: &CodebaseMetadata, closure: Span) -> Option<TUnion> {
        return match self {
            Self::Container(union) => Some(union.clone()),
            Self::Application => table.made(codebase, APPLICATION_KEY),
            Self::Parameters => Some(get_mixed_keyed_array()),
            Self::Abstract => Some(get_string()),
            Self::Subscribed(names) => {
                let unions: Option<Vec<TUnion>> = names
                    .iter()
                    .map(|name| return table.subscribed(codebase, name))
                    .collect();
                combined(codebase, unions?)
            }
            Self::ExtenderInput(names) => {
                let unions: Option<Vec<TUnion>> = names
                    .iter()
                    .map(|name| return table.extender_input(codebase, name, closure))
                    .collect();
                combined(codebase, unions?)
            }
            Self::Attribute(names) => {
                let unions: Option<Vec<TUnion>> = names
                    .iter()
                    .map(|name| return class_union(codebase, name))
                    .collect();
                combined(codebase, unions?)
            }
            Self::Unknown => None,
        };
    }
}

impl Pending {
    pub(super) fn typed(&self, table: &Table, codebase: &CodebaseMetadata) -> Vec<Typed> {
        return self
            .roles
            .iter()
            .enumerate()
            .filter_map(|(position, role)| {
                return role.union(table, codebase, self.span).map(|union| {
                    return Typed {
                        closure: self.closure,
                        position,
                        union,
                    };
                });
            })
            .collect();
    }
}

pub(super) struct Found<'a> {
    artifacts: &'a AnalysisArtifacts,
    file: &'a File,
    collected: Collected,
}

impl<'a> Found<'a> {
    pub(super) fn new(artifacts: &'a AnalysisArtifacts, file: &'a File) -> Self {
        return Self {
            artifacts,
            file,
            collected: Collected::default(),
        };
    }

    pub(super) fn record(self, table: &mut Table, codebase: &CodebaseMetadata) -> Vec<Pending> {
        let pending = self
            .collected
            .typings
            .iter()
            .map(|typing| {
                return Pending {
                    closure: build_synthetic_name(CLOSURE, self.file, typing.closure),
                    span: typing.closure,
                    roles: typing.roles.clone(),
                };
            })
            .collect();
        self.collected.record(table, codebase);
        return pending;
    }
}

#[derive(Default)]
struct Collected {
    records: Vec<Record>,
    accessors: Vec<(String, Vec<String>)>,
    bodies: BTreeMap<(u32, u32), Body>,
    frames: Vec<Frame>,
    typings: Vec<Typing>,
    classes: Vec<String>,
    scopes: Vec<Scope>,
    branching: usize,
    inactive: usize,
    in_accessor: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Scope {
    Active,
    Conditional,
    Inactive,
}

pub(super) struct Collector<'c, 'arena> {
    pub(super) names: &'c ResolvedNames<'arena>,
    pub(super) codebase: &'c CodebaseMetadata,
    pub(super) table: &'c Table,
    pub(super) registered: &'c RegisteredProviders,
    pub(super) builders: &'c Builders,
}

fn first_parameter(parameters: &FunctionLikeParameterList<'_>) -> Option<Vec<u8>> {
    return parameters
        .parameters
        .first()
        .map(|parameter| return parameter.variable.name.to_vec());
}

fn returns_input(value: &Expression<'_>, input: Option<&[u8]>) -> bool {
    return matches!((value.unparenthesized(), input), (Expression::Variable(Variable::Direct(variable)), Some(input)) if variable.name == input);
}

impl Collector<'_, '_> {
    fn strings(&self, artifacts: &AnalysisArtifacts, expression: &Expression<'_>) -> Vec<String> {
        let Some(union) = type_of(artifacts, expression) else {
            return class_or_string(self.names, expression)
                .into_iter()
                .collect();
        };
        let literal = literal_strings(union);
        if !literal.is_empty() && literal.len() == union.types.len() {
            return literal;
        }
        return listed(union);
    }

    fn concrete(&self, artifacts: &AnalysisArtifacts, expression: &Expression<'_>) -> Concrete {
        match expression.unparenthesized() {
            Expression::Closure(closure) => return Concrete::Closure(closure.span()),
            Expression::ArrowFunction(arrow) => return Concrete::Closure(arrow.span()),
            _ => {}
        }
        let Some(union) = type_of(artifacts, expression) else {
            return class_or_string(self.names, expression).map_or(Concrete::Unknown, |name| {
                return Concrete::Names(vec![name], None);
            });
        };
        let literal = literal_strings(union);
        if !literal.is_empty() && literal.len() == union.types.len() {
            return Concrete::Names(literal, Some(union.clone()));
        }
        let listed = listed(union);
        if !listed.is_empty() {
            return Concrete::Listed(listed, union.clone());
        }
        return known(union).map_or(Concrete::Unknown, Concrete::Value);
    }

    fn hints(&self, hint: Option<&FunctionLikeReturnTypeHint<'_>>) -> Vec<String> {
        let mut found = Vec::new();
        if let Some(hint) = hint {
            hint_classes(self.names, &hint.hint, None, &mut found);
        }
        return found;
    }

    fn receives_container(&self, artifacts: &AnalysisArtifacts, object: &Expression<'_>) -> bool {
        let Some(union) = type_of(artifacts, object) else {
            return false;
        };
        return classes_of(union, None, Reading::Objects)
            .known()
            .iter()
            .any(|class| return self.table.is_container(self.codebase, class));
    }

    fn receives(
        &self,
        artifacts: &AnalysisArtifacts,
        object: &Expression<'_>,
        class: &[u8],
    ) -> bool {
        let Some(union) = type_of(artifacts, object) else {
            return false;
        };
        let Classes::Known(classes) = classes_of(union, None, Reading::Objects) else {
            return false;
        };
        return classes.iter().any(|known| {
            return known.as_bytes().eq_ignore_ascii_case(class)
                || self.codebase.is_instance_of(known.as_bytes(), class);
        });
    }

    fn static_class(&self, class: &Expression<'_>) -> Option<String> {
        let Expression::Identifier(identifier) = class else {
            return None;
        };
        return Some(String::from_utf8_lossy(self.names.get(identifier)).into_owned());
    }

    fn static_container(&self, class: &Expression<'_>) -> bool {
        return self
            .static_class(class)
            .is_some_and(|name| return self.table.is_container(self.codebase, &name));
    }

    fn receiver(artifacts: &AnalysisArtifacts, object: &Expression<'_>) -> Role {
        return type_of(artifacts, object)
            .and_then(known)
            .map_or(Role::Unknown, Role::Container);
    }

    fn static_receiver(&self, class: &Expression<'_>) -> Role {
        return self
            .static_class(class)
            .and_then(|name| return self.table.accessor(&name).map(str::to_owned))
            .and_then(|accessor| return self.table.made(self.codebase, &accessor))
            .map_or(Role::Unknown, Role::Container);
    }

    fn type_closure(
        expression: Option<&Expression<'_>>,
        roles: Vec<Role>,
        found: &mut Found<'_>,
    ) -> Option<Span> {
        let closure = match expression.map(Expression::unparenthesized) {
            Some(Expression::Closure(closure)) => closure.span(),
            Some(Expression::ArrowFunction(arrow)) => arrow.span(),
            _ => return None,
        };
        found.collected.typings.push(Typing { closure, roles });
        return Some(closure);
    }

    const fn condition(found: &Found<'_>, condition: Condition) -> Condition {
        return if found.collected.branching > 0 {
            Condition::Conditional
        } else {
            condition
        };
    }

    fn register(
        &self,
        registers: Registers,
        list: &ArgumentList<'_>,
        receiver: Role,
        found: &mut Found<'_>,
    ) {
        let artifacts = found.artifacts;
        match registers {
            Registers::Bind(binder) => self.bind(binder, list, receiver, found),
            Registers::Extend => {
                let Some(extended) = argument(list, 0, "abstract") else {
                    return;
                };
                let abstracts = self.strings(artifacts, extended);
                let closure = Self::type_closure(
                    argument(list, 1, "closure"),
                    vec![Role::ExtenderInput(abstracts.clone()), receiver],
                    found,
                );
                found.collected.records.push(Record::Extend {
                    abstracts,
                    closure,
                    condition: Self::condition(found, Condition::Always),
                });
            }
            Registers::Callback(callback) => self.callback(callback, list, receiver, found),
            Registers::Alias => {
                if let (Some(abstract_), Some(alias)) =
                    (argument(list, 0, "abstract"), argument(list, 1, "alias"))
                {
                    found.collected.records.push(Record::Alias {
                        abstracts: self.strings(artifacts, abstract_),
                        aliases: self.strings(artifacts, alias),
                    });
                }
            }
            Registers::Tag => {
                let Some(abstracts) = argument(list, 0, "abstracts") else {
                    return;
                };
                let tags = list
                    .arguments
                    .iter()
                    .skip(1)
                    .flat_map(|tag| return self.strings(artifacts, argument_value(tag)))
                    .collect();
                found.collected.records.push(Record::Tag {
                    abstracts: self.strings(artifacts, abstracts),
                    tags,
                });
            }
            Registers::Handler => {
                let Some(attribute) = argument(list, 0, "attribute") else {
                    return;
                };
                let attributes = self.strings(artifacts, attribute);
                let closure = Self::type_closure(
                    argument(list, 1, "handler"),
                    vec![Role::Attribute(attributes.clone()), receiver, Role::Unknown],
                    found,
                );
                found.collected.records.push(Record::Handler {
                    attributes,
                    closure,
                });
            }
            Registers::Give(_) | Registers::Builder(_) => {}
        }
    }

    fn callback(
        &self,
        callback: Callback,
        list: &ArgumentList<'_>,
        receiver: Role,
        found: &mut Found<'_>,
    ) {
        let artifacts = found.artifacts;
        let Some(first) =
            argument(list, 0, "abstract").or_else(|| return argument(list, 0, "attribute"))
        else {
            return;
        };
        let (named, closure) = match first.unparenthesized() {
            Expression::Closure(_) | Expression::ArrowFunction(_) => (Vec::new(), Some(first)),
            _ => (
                self.strings(artifacts, first),
                argument(list, 1, "callback"),
            ),
        };
        let subject = if named.is_empty() {
            Role::Unknown
        } else {
            Role::Subscribed(named.clone())
        };
        let roles = match callback {
            Callback::Resolving => vec![subject, receiver],
            Callback::BeforeResolving => vec![Role::Abstract, Role::Parameters, receiver],
            Callback::Rebinding => vec![receiver, subject],
            Callback::AttributeResolving => vec![Role::Attribute(named), Role::Unknown, receiver],
        };
        Self::type_closure(closure, roles, found);
    }

    fn bind(&self, binder: Binder, list: &ArgumentList<'_>, receiver: Role, found: &mut Found<'_>) {
        let artifacts = found.artifacts;
        let Some(first) = argument(list, 0, "abstract") else {
            return;
        };
        let condition = match binder {
            Binder::Bind(condition) => Self::condition(found, condition),
            Binder::Instance => Self::condition(found, Condition::Always),
        };
        let concrete_name = match binder {
            Binder::Bind(_) => "concrete",
            Binder::Instance => "instance",
        };
        let (abstracts, concrete) = match self.concrete(artifacts, first) {
            Concrete::Closure(span) => (Abstracts::Hinted(span), Concrete::Closure(span)),
            _ => (
                Abstracts::Names(self.strings(artifacts, first)),
                argument(list, 1, concrete_name).map_or(Concrete::Itself, |concrete| {
                    return self.concrete(artifacts, concrete);
                }),
            ),
        };
        if let Concrete::Closure(_) = concrete {
            let closure = match abstracts {
                Abstracts::Hinted(_) => Some(first),
                Abstracts::Names(_) => argument(list, 1, concrete_name),
            };
            Self::type_closure(closure, vec![receiver, Role::Parameters], found);
        }
        found.collected.records.push(Record::Bind {
            abstracts,
            concrete,
            binder,
            condition,
        });
    }

    fn pairs(&self, pairs: Pairs, list: &ArgumentList<'_>, found: &mut Found<'_>) {
        let artifacts = found.artifacts;
        let Some(array) = argument(list, 0, "bindings")
            .or_else(|| return argument(list, 0, "singletons"))
            .or_else(|| return argument(list, 0, "scopedsingletons"))
        else {
            return;
        };
        let condition = Self::condition(found, Condition::Always);
        let elements = match array.unparenthesized() {
            Expression::Array(array) => array.elements.as_slice(),
            Expression::LegacyArray(array) => array.elements.as_slice(),
            other => {
                if let Some(union) = type_of(artifacts, other) {
                    found
                        .collected
                        .records
                        .extend(typed_pairs(pairs, union, condition));
                }
                return;
            }
        };
        for element in elements {
            let record = match element {
                ArrayElement::KeyValue(pair) => {
                    Self::type_closure(
                        Some(pair.value),
                        vec![Role::Application, Role::Parameters],
                        found,
                    );
                    Record::Bind {
                        abstracts: Abstracts::Names(self.strings(artifacts, pair.key)),
                        concrete: self.concrete(artifacts, pair.value),
                        binder: Binder::Bind(condition),
                        condition,
                    }
                }
                ArrayElement::Value(single) if pairs == Pairs::Singletons => Record::Bind {
                    abstracts: Abstracts::Names(self.strings(artifacts, single.value)),
                    concrete: Concrete::Itself,
                    binder: Binder::Bind(condition),
                    condition,
                },
                ArrayElement::Value(_) | ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {
                    continue;
                }
            };
            found.collected.records.push(record);
        }
    }

    fn give(&self, call: &MethodCall<'_>, giving: Giving, found: &mut Found<'_>) {
        let artifacts = found.artifacts;
        let built = self.builders.at(found.file.file_id(), call.span());
        if built.is_empty() {
            return;
        }
        let given = match giving {
            Giving::Value => {
                let implementation = argument(&call.argument_list, 0, "implementation");
                let receiver = self.builder_receiver(built);
                Self::type_closure(implementation, vec![receiver, Role::Parameters], found);
                implementation.map_or(Given::Concrete(Concrete::Unknown), |implementation| {
                    return Given::Concrete(self.concrete(artifacts, implementation));
                })
            }
            Giving::Tagged => Given::Tagged(
                argument(&call.argument_list, 0, "tag")
                    .map_or_else(Vec::new, |tag| return self.strings(artifacts, tag)),
            ),
            Giving::Config => Given::Config,
        };
        let site = Self::condition(found, Condition::Always);
        for Built { builder, condition } in built {
            let Some(needs) = &builder.needs else {
                continue;
            };
            found.collected.records.push(Record::Give {
                consumers: builder.consumers.clone(),
                needs: vec![needs.clone()],
                given: given.clone(),
                condition: match condition {
                    Condition::Always => site,
                    Condition::Conditional => Condition::Conditional,
                },
            });
        }
    }

    fn builder_receiver(&self, built: &[Built]) -> Role {
        let unions: Option<Vec<TUnion>> = built
            .iter()
            .map(|built| {
                return built
                    .builder
                    .receiver
                    .as_deref()
                    .and_then(|receiver| return class_union(self.codebase, receiver));
            })
            .collect();
        return unions
            .and_then(|unions| return combined(self.codebase, unions))
            .map_or(Role::Unknown, Role::Container);
    }

    fn enter_closure(
        &self,
        span: Span,
        parameters: &FunctionLikeParameterList<'_>,
        hint: Option<&FunctionLikeReturnTypeHint<'_>>,
        found: &mut Found<'_>,
    ) {
        let span = range(span);
        found.collected.bodies.entry(span).or_default().hints = self.hints(hint);
        found
            .collected
            .frames
            .push(Frame::of(Some(span), first_parameter(parameters)));
        found.collected.branching = found.collected.branching.saturating_add(1);
    }
}

fn returned(
    artifacts: &AnalysisArtifacts,
    value: &Expression<'_>,
    input: Option<&[u8]>,
) -> Yielded {
    return Yielded {
        union: type_of(artifacts, value).and_then(known),
        input: returns_input(value, input),
    };
}

fn typed_pairs(pairs: Pairs, union: &TUnion, condition: Condition) -> Vec<Record> {
    let mut records = Vec::new();
    for entries in of_type(union).arrays() {
        for (key, value) in entries {
            let names = texts(value);
            let concrete = if names.len() == value.iter().count() && !names.is_empty() {
                Concrete::Names(names.clone(), None)
            } else {
                Concrete::Unknown
            };
            let (abstracts, concrete) = match (key, pairs) {
                (Key::Text(abstract_), _) => (vec![abstract_.clone()], concrete),
                (Key::Int(_), Pairs::Singletons) => (names, Concrete::Itself),
                (Key::Int(_) | Key::Unknown, Pairs::Bindings)
                | (Key::Unknown, Pairs::Singletons) => {
                    continue;
                }
            };
            records.push(Record::Bind {
                abstracts: Abstracts::Names(abstracts),
                concrete,
                binder: Binder::Bind(condition),
                condition,
            });
        }
    }
    return records;
}

pub(super) const fn opens_branch(operator: &BinaryOperator<'_>) -> bool {
    return matches!(
        operator,
        BinaryOperator::And(_)
            | BinaryOperator::Or(_)
            | BinaryOperator::LowAnd(_)
            | BinaryOperator::LowOr(_)
            | BinaryOperator::NullCoalesce(_)
    );
}

macro_rules! branches {
    ($state:ty, $enter:path, $leave:path; $($walk_in:ident, $walk_out:ident, $node:ident;)*) => {
        $(
            fn $walk_in(&self, _: &'ast $node<'arena>, state: &mut $state) {
                $enter(state);
            }

            fn $walk_out(&self, _: &'ast $node<'arena>, state: &mut $state) {
                $leave(state);
            }
        )*
    };
}

pub(super) use branches;

const fn enter(found: &mut Found<'_>) {
    found.collected.branching = found.collected.branching.saturating_add(1);
}

const fn leave(found: &mut Found<'_>) {
    found.collected.branching = found.collected.branching.saturating_sub(1);
}

impl<'ast, 'arena> Walker<'ast, 'arena, Found<'_>> for Collector<'_, 'arena> {
    branches! {
        Found<'_>, enter, leave;
        walk_in_if, walk_out_if, If;
        walk_in_switch, walk_out_switch, Switch;
        walk_in_for, walk_out_for, For;
        walk_in_foreach, walk_out_foreach, Foreach;
        walk_in_while, walk_out_while, While;
        walk_in_do_while, walk_out_do_while, DoWhile;
        walk_in_try, walk_out_try, Try;
        walk_in_conditional, walk_out_conditional, Conditional;
        walk_in_match, walk_out_match, Match;
    }

    fn walk_in_binary(&self, binary: &'ast Binary<'arena>, found: &mut Found<'_>) {
        if opens_branch(&binary.operator) {
            found.collected.branching = found.collected.branching.saturating_add(1);
        }
    }

    fn walk_out_binary(&self, binary: &'ast Binary<'arena>, found: &mut Found<'_>) {
        if opens_branch(&binary.operator) {
            found.collected.branching = found.collected.branching.saturating_sub(1);
        }
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, found: &mut Found<'_>) {
        let name =
            String::from_utf8_lossy(self.names.resolve(&class.name).unwrap_or(class.name.value))
                .into_owned();
        let scope = match self.registered.executed(&name) {
            Some(Condition::Conditional) => Scope::Conditional,
            None if self
                .codebase
                .is_instance_of(name.as_bytes(), SERVICE_PROVIDER) =>
            {
                Scope::Inactive
            }
            Some(Condition::Always) | None => Scope::Active,
        };
        match scope {
            Scope::Conditional => {
                found.collected.branching = found.collected.branching.saturating_add(1);
            }
            Scope::Inactive => {
                found.collected.inactive = found.collected.inactive.saturating_add(1);
            }
            Scope::Active => {}
        }
        found.collected.scopes.push(scope);
        found.collected.classes.push(name);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, found: &mut Found<'_>) {
        found.collected.classes.pop();
        match found.collected.scopes.pop() {
            Some(Scope::Conditional) => {
                found.collected.branching = found.collected.branching.saturating_sub(1);
            }
            Some(Scope::Inactive) => {
                found.collected.inactive = found.collected.inactive.saturating_sub(1);
            }
            Some(Scope::Active) | None => {}
        }
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, found: &mut Found<'_>) {
        found.collected.in_accessor = method.name.value.eq_ignore_ascii_case(ACCESSOR);
        found.collected.frames.push(Frame::of(None, None));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, found: &mut Found<'_>) {
        found.collected.in_accessor = false;
        found.collected.frames.pop();
    }

    fn walk_in_function(&self, _: &'ast Function<'arena>, found: &mut Found<'_>) {
        found.collected.frames.push(Frame::of(None, None));
        found.collected.branching = found.collected.branching.saturating_add(1);
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, found: &mut Found<'_>) {
        found.collected.frames.pop();
        found.collected.branching = found.collected.branching.saturating_sub(1);
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, found: &mut Found<'_>) {
        self.enter_closure(
            closure.span(),
            &closure.parameter_list,
            closure.return_type_hint.as_ref(),
            found,
        );
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, found: &mut Found<'_>) {
        found.collected.frames.pop();
        found.collected.branching = found.collected.branching.saturating_sub(1);
    }

    fn walk_in_arrow_function(&self, arrow: &'ast ArrowFunction<'arena>, found: &mut Found<'_>) {
        let artifacts = found.artifacts;
        self.enter_closure(
            arrow.span(),
            &arrow.parameter_list,
            arrow.return_type_hint.as_ref(),
            found,
        );
        let input = first_parameter(&arrow.parameter_list);
        let returned = returned(artifacts, arrow.expression, input.as_deref());
        found
            .collected
            .bodies
            .entry(range(arrow.span()))
            .or_default()
            .returns
            .push(returned);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, found: &mut Found<'_>) {
        found.collected.frames.pop();
        found.collected.branching = found.collected.branching.saturating_sub(1);
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, found: &mut Found<'_>) {
        let artifacts = found.artifacts;
        let Some(value) = statement.value else {
            return;
        };
        let Some(frame) = found.collected.frames.last().cloned() else {
            return;
        };
        if let Some(closure) = frame.closure {
            let returned = returned(artifacts, value, frame.input.as_deref());
            found
                .collected
                .bodies
                .entry(closure)
                .or_default()
                .returns
                .push(returned);
            return;
        }
        if let (true, Some(class)) = (
            found.collected.in_accessor,
            found.collected.classes.last().cloned(),
        ) {
            found
                .collected
                .accessors
                .push((class, self.strings(artifacts, value)));
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, found: &mut Found<'_>) {
        if found.collected.inactive > 0 {
            return;
        }
        let artifacts = found.artifacts;
        let Some(registers) = named(&call.method) else {
            return;
        };
        match registers {
            Registers::Builder(pairs) => {
                if self.receives(artifacts, call.object, APPLICATION_BUILDER) {
                    self.pairs(pairs, &call.argument_list, found);
                }
            }
            Registers::Give(giving) => self.give(call, giving, found),
            other => {
                if self.receives_container(artifacts, call.object) {
                    let receiver = Self::receiver(artifacts, call.object);
                    self.register(other, &call.argument_list, receiver, found);
                }
            }
        }
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        found: &mut Found<'_>,
    ) {
        if found.collected.inactive > 0 {
            return;
        }
        let Some(registers) = named(&call.method) else {
            return;
        };
        if self.static_container(call.class) {
            let receiver = self.static_receiver(call.class);
            self.register(registers, &call.argument_list, receiver, found);
        }
    }
}

impl Collected {
    fn body_returns(
        &self,
        codebase: &CodebaseMetadata,
        closure: Option<Span>,
        input: bool,
    ) -> Vec<Returned> {
        let Some(body) = closure.and_then(|closure| return self.bodies.get(&range(closure))) else {
            return vec![Returned::Unknown];
        };
        let returned: Option<Vec<Returned>> = body
            .returns
            .iter()
            .map(|value| {
                if input && value.input {
                    return Some(Returned::Input);
                }
                return value.union.clone().map(Returned::Type);
            })
            .collect();
        if let Some(returned) = returned.filter(|returned| return !returned.is_empty()) {
            return returned;
        }
        let hinted: Option<Vec<TUnion>> = body
            .hints
            .iter()
            .map(|hint| return class_union(codebase, hint))
            .collect();
        return combined(codebase, hinted.into_iter().flatten()).map_or_else(
            || return vec![Returned::Unknown],
            |union| return vec![Returned::Type(union)],
        );
    }

    fn closure_produced(&self, codebase: &CodebaseMetadata, closure: Span) -> Produced {
        let returned: Option<Vec<TUnion>> = self
            .body_returns(codebase, Some(closure), false)
            .into_iter()
            .map(|returned| {
                return match returned {
                    Returned::Type(union) => Some(union),
                    Returned::Input | Returned::Unknown => None,
                };
            })
            .collect();
        return returned
            .and_then(|unions| return combined(codebase, unions))
            .map_or(Produced::Unknown, Produced::Type);
    }

    fn produced(
        &self,
        codebase: &CodebaseMetadata,
        abstract_: &str,
        concrete: &Concrete,
        binder: Binder,
    ) -> Vec<Produced> {
        return match (concrete, binder) {
            (Concrete::Itself, _) => vec![Produced::Resolve(abstract_.to_owned())],
            (Concrete::Closure(closure), _) => vec![self.closure_produced(codebase, *closure)],
            (Concrete::Names(names, _), Binder::Bind(_)) => names
                .iter()
                .map(|name| return Produced::Resolve(name.clone()))
                .collect(),
            (
                Concrete::Names(_, Some(union))
                | Concrete::Listed(_, union)
                | Concrete::Value(union),
                Binder::Instance,
            ) => vec![known(union).map_or(Produced::Unknown, Produced::Type)],
            (Concrete::Listed(..) | Concrete::Value(_) | Concrete::Unknown, Binder::Bind(_))
            | (Concrete::Names(_, None) | Concrete::Unknown, Binder::Instance) => {
                vec![Produced::Unknown]
            }
        };
    }

    fn given(&self, codebase: &CodebaseMetadata, needs: &str, given: &Given) -> Vec<Produced> {
        let primitive = needs.starts_with(PRIMITIVE);
        return match given {
            Given::Concrete(Concrete::Closure(closure)) => {
                vec![self.closure_produced(codebase, *closure)]
            }
            Given::Concrete(
                Concrete::Names(_, Some(union))
                | Concrete::Listed(_, union)
                | Concrete::Value(union),
            ) if primitive => vec![known(union).map_or(Produced::Unknown, Produced::Type)],
            Given::Concrete(Concrete::Names(_, None)) if primitive => vec![Produced::Unknown],
            Given::Concrete(Concrete::Names(names, _)) => names
                .iter()
                .map(|name| return Produced::Resolve(name.clone()))
                .collect(),
            Given::Concrete(Concrete::Listed(names, _)) => vec![Produced::Each(names.clone())],
            Given::Concrete(Concrete::Value(union)) => vec![Produced::Type(union.clone())],
            Given::Concrete(Concrete::Itself | Concrete::Unknown) | Given::Config => {
                vec![Produced::Unknown]
            }
            Given::Tagged(tags) => tags
                .iter()
                .map(|tag| return Produced::Tagged(tag.clone()))
                .collect(),
        };
    }

    fn record_bind(
        &self,
        table: &mut Table,
        codebase: &CodebaseMetadata,
        abstracts: &Abstracts,
        concrete: &Concrete,
        binder: Binder,
        condition: Condition,
    ) {
        let abstracts = match abstracts {
            Abstracts::Names(names) => names.clone(),
            Abstracts::Hinted(closure) => self
                .bodies
                .get(&range(*closure))
                .map_or_else(Vec::new, |body| return body.hints.clone()),
        };
        for abstract_ in &abstracts {
            let produced = self.produced(codebase, abstract_, concrete, binder);
            let condition =
                Condition::of(abstracts.len().saturating_mul(produced.len()), condition);
            for produced in produced {
                table.bind(
                    abstract_.clone(),
                    Bound {
                        produced,
                        condition,
                    },
                );
            }
        }
    }

    fn record_give(
        &self,
        table: &mut Table,
        codebase: &CodebaseMetadata,
        consumers: &[String],
        needs: &[String],
        given: &Given,
        condition: Condition,
    ) {
        for consumer in consumers {
            for need in needs {
                let produced = self.given(codebase, need, given);
                let condition =
                    Condition::of(needs.len().saturating_mul(produced.len()), condition);
                for produced in produced {
                    table.contextual(
                        consumer.clone(),
                        need.clone(),
                        Bound {
                            produced,
                            condition,
                        },
                    );
                }
            }
        }
    }

    pub(super) fn record(self, table: &mut Table, codebase: &CodebaseMetadata) {
        for record in &self.records {
            match record {
                Record::Bind {
                    abstracts,
                    concrete,
                    binder,
                    condition,
                } => self.record_bind(table, codebase, abstracts, concrete, *binder, *condition),
                Record::Extend {
                    abstracts,
                    closure,
                    condition,
                } => {
                    let returns = self.body_returns(codebase, *closure, true);
                    let condition = Condition::of(abstracts.len(), *condition);
                    for abstract_ in abstracts {
                        table
                            .extenders
                            .entry(abstract_.clone())
                            .or_default()
                            .push(Extender {
                                returns: returns.clone(),
                                condition,
                                closure: *closure,
                            });
                    }
                }
                Record::Alias { abstracts, aliases } => {
                    if let ([abstract_], [alias]) = (abstracts.as_slice(), aliases.as_slice()) {
                        table.aliases.insert(alias.clone(), abstract_.clone());
                    }
                }
                Record::Tag { abstracts, tags } => {
                    for tag in tags {
                        table
                            .tags
                            .entry(tag.clone())
                            .or_default()
                            .extend(abstracts.iter().cloned());
                    }
                }
                Record::Handler {
                    attributes,
                    closure,
                } => {
                    let returns = self.body_returns(codebase, *closure, false);
                    for attribute in attributes {
                        table
                            .handlers
                            .insert(attribute.to_ascii_lowercase(), returns.clone());
                    }
                }
                Record::Give {
                    consumers,
                    needs,
                    given,
                    condition,
                } => self.record_give(table, codebase, consumers, needs, given, *condition),
            }
        }
        for (facade, names) in self.accessors {
            if let [name] = names.as_slice() {
                table
                    .accessors
                    .insert(facade.to_ascii_lowercase(), name.clone());
            }
        }
    }
}

fn attribute_text(
    attribute: &AttributeMetadata,
    position: usize,
    name: &[u8],
) -> Option<Vec<String>> {
    let argument = attribute
        .arguments
        .iter()
        .enumerate()
        .find(|(index, argument)| {
            return argument.name.map_or(*index == position, |named| {
                return named.as_bytes().eq_ignore_ascii_case(name);
            });
        })
        .map(|(_, argument)| return argument)?;
    let union = argument.value_type.as_ref()?;
    let literal = literal_strings(union);
    if !literal.is_empty() && literal.len() == union.types.len() {
        return Some(literal);
    }
    return Some(listed(union));
}

pub(super) fn attribute_strings(
    attribute: &AttributeMetadata,
    position: usize,
    name: &[u8],
) -> Vec<String> {
    return attribute_text(attribute, position, name).unwrap_or_default();
}

pub(super) fn attributed(codebase: &CodebaseMetadata) -> BTreeMap<String, Vec<Bound>> {
    let mut attributed = BTreeMap::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "each class adds its own entry to an ordered map, so the order classes are visited in does not matter"
    )]
    for (name, class) in &codebase.class_likes {
        let binds: Vec<(Vec<String>, bool)> = class
            .attributes
            .iter()
            .filter_map(|attribute| {
                let concrete = attribute_strings(attribute, 0, b"concrete");
                if attribute
                    .name
                    .as_bytes()
                    .eq_ignore_ascii_case(BIND_WHEN_ATTRIBUTE)
                {
                    return Some((concrete, false));
                }
                if !attribute
                    .name
                    .as_bytes()
                    .eq_ignore_ascii_case(BIND_ATTRIBUTE)
                {
                    return None;
                }
                let wildcard = attribute_text(attribute, 1, b"environments")
                    .is_none_or(|environments| return environments == [WILDCARD]);
                return Some((concrete, wildcard));
            })
            .collect();
        if binds.is_empty() {
            continue;
        }
        let always = matches!(binds.as_slice(), [(concrete, true)] if concrete.len() == 1);
        let bounds = binds
            .into_iter()
            .flat_map(|(concrete, _)| return concrete)
            .map(|concrete| {
                return Bound {
                    produced: Produced::Resolve(concrete),
                    condition: if always {
                        Condition::Always
                    } else {
                        Condition::Conditional
                    },
                };
            })
            .collect();
        attributed.insert(name.to_string(), bounds);
    }
    return attributed;
}

pub(super) fn provider_pairs(
    codebase: &CodebaseMetadata,
    registered: &RegisteredProviders,
    table: &mut Table,
) {
    for provider in registered.providers() {
        for (property, pairs) in [
            (BINDINGS_PROPERTY, Pairs::Bindings),
            (SINGLETONS_PROPERTY, Pairs::Singletons),
        ] {
            let Some(default) = codebase
                .get_property(provider.class.as_bytes(), property)
                .and_then(|property| return property.default_type_metadata.as_ref())
            else {
                continue;
            };
            let collected = Collected {
                records: typed_pairs(pairs, &default.type_union, provider.condition),
                ..Collected::default()
            };
            collected.record(table, codebase);
        }
    }
}

pub(super) fn union_of(codebase: &CodebaseMetadata, unions: Vec<Option<TUnion>>) -> Option<TUnion> {
    let unions: Option<Vec<TUnion>> = unions.into_iter().collect();
    return combined(codebase, unions?);
}
