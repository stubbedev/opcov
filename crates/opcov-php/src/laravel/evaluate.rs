use std::cell::RefCell;
use std::collections::{BTreeMap, HashMap};

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    Access, Argument, ArgumentList, ArrayElement, BinaryOperator, Call, ClassLikeConstantSelector,
    ClassLikeMemberSelector, Expression, FunctionLikeParameter, Literal, MagicConstant, MatchArm,
    PartialApplication, UnaryPrefixOperator, Variable,
};
use mago_syntax::walker::Walker;

use super::bindings::Table;
use super::units::{
    Certainty, Collector, Index, Jump, Loop, Node, Receiver, Registering, Registration, Unit,
    Units, Variables, Write, property_variable, variable_name, variable_property,
};
use super::values::{
    Contextual, Key, Member, Possible, Value, insert, key_of, key_value, next_index, of_atomic,
    of_type,
};
use crate::analysis::{Context, with_analysis};
use crate::hierarchy::Hierarchy;
use crate::inferred::ByReference;
use crate::syntax::{argument_value, hint_classes};

pub(crate) const DISPATCHER: &str = "Illuminate\\Contracts\\Events\\Dispatcher";
pub(crate) const EVENT_FACADE: &str = "Illuminate\\Support\\Facades\\Event";
pub(crate) const EVENT_SERVICE_PROVIDER: &str =
    "Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider";
const APPLICATION: &str = "Illuminate\\Foundation\\Application";
const DISCOVER_EVENTS: &str = "Illuminate\\Foundation\\Events\\DiscoverEvents";
const APPLICATION_BUILDER: &str = "Illuminate\\Foundation\\Configuration\\ApplicationBuilder";
pub(crate) const CONTAINER: &str = "Illuminate\\Contracts\\Container\\Container";
const ARR: &str = "Illuminate\\Support\\Arr";
const QUEUEABLE: &str = "Illuminate\\Events\\queueable";
const EVENTS_BINDING: &str = "events";
const APP_DIRECTORY: &str = "app";
const ROUNDS: usize = 16;
const BINDINGS: usize = 4096;
const DEPTH: usize = 8;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Found {
    Listen {
        events: Possible,
        listener: Option<Possible>,
    },
    Subscribe(Possible),
    DisableDiscovery,
    DiscoveryPaths {
        replaces: bool,
        paths: Possible,
    },
    Configured,
    WithEvents(Option<Possible>),
    GuessesClassNames,
    Property {
        class: String,
        property: String,
        value: Possible,
    },
    Give {
        file: FileId,
        call: (u32, u32),
        builders: Possible,
        conditional: bool,
    },
}

#[derive(Debug, Clone, Default, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct Arguments {
    positional: Vec<Possible>,
    named: BTreeMap<String, Possible>,
}

impl Arguments {
    pub(crate) const fn positional(positional: Vec<Possible>) -> Self {
        return Self {
            positional,
            named: BTreeMap::new(),
        };
    }
}

#[derive(Debug, Clone)]
struct Callee {
    lookup: String,
    late: Option<String>,
    this: Option<String>,
    own: bool,
}

#[derive(Debug, Clone)]
struct Ran {
    returned: Possible,
    properties: Env,
}

#[derive(Debug, Default)]
struct Paths {
    fall: Option<Env>,
    breaks: Vec<(usize, Env)>,
    continues: Vec<(usize, Env)>,
    returns: Option<Env>,
}

impl Paths {
    fn absorb(&mut self, other: Self) {
        self.breaks.extend(other.breaks);
        self.continues.extend(other.continues);
        self.returns = joined_some(self.returns.take(), other.returns);
    }

    fn leave(&mut self, levels: Self) -> (Option<Env>, Option<Env>) {
        let mut broken = None;
        let mut continued = None;
        for (level, env) in levels.breaks {
            if level <= 1 {
                broken = joined_some(broken, Some(env));
            } else {
                self.breaks.push((level.saturating_sub(1), env));
            }
        }
        for (level, env) in levels.continues {
            if level <= 1 {
                continued = joined_some(continued, Some(env));
            } else {
                self.continues.push((level.saturating_sub(1), env));
            }
        }
        self.returns = joined_some(self.returns.take(), levels.returns);
        return (broken, continued);
    }
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Frame {
    pub(crate) own: Option<String>,
    pub(crate) late: Option<String>,
    pub(crate) this: Option<String>,
    pub(crate) arguments: Option<Arguments>,
    pub(crate) properties: BTreeMap<String, Possible>,
}

impl Frame {
    pub(crate) fn of(class: Option<&str>) -> Self {
        let class = class.map(str::to_owned);
        return Self {
            own: class.clone(),
            late: class.clone(),
            this: class,
            arguments: None,
            properties: BTreeMap::new(),
        };
    }
}

type Env = BTreeMap<String, Possible>;
type Snapshots = Vec<Vec<Env>>;

struct View<'v, 'ast, 'arena> {
    units: &'v Units<'ast, 'arena>,
    names: &'v ResolvedNames<'arena>,
    artifacts: Option<&'v AnalysisArtifacts>,
    directory: String,
    file: FileId,
}

struct Scope<'s, 'ast, 'arena> {
    view: &'s View<'s, 'ast, 'arena>,
    unit: &'s Unit<'ast, 'arena>,
    frame: &'s Frame,
    env: &'s Env,
}

pub(crate) struct Evaluator<'e> {
    context: &'e Context<'e>,
    files: &'e HashMap<FileId, &'e File>,
    table: Option<&'e Table>,
    by_reference: ByReference,
    found: RefCell<Vec<Found>>,
    stack: RefCell<Vec<(String, String)>>,
    calls: RefCell<BTreeMap<Invoked, (Ran, Vec<Found>)>>,
    assumed: RefCell<BTreeMap<(String, String), Possible>>,
}

type Invoked = (
    String,
    String,
    Option<String>,
    Option<String>,
    Option<Arguments>,
    Env,
);

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn directory_of(file: &File) -> String {
    let name = text(file.name.as_ref());
    return name
        .rsplit_once('/')
        .map_or_else(String::new, |(directory, _)| return directory.to_owned());
}

fn arguments<'a, 'arena>(
    list: &'a ArgumentList<'arena>,
) -> Vec<(Option<String>, &'a Expression<'arena>)> {
    return list
        .arguments
        .iter()
        .map(|argument| {
            let name = match argument {
                Argument::Positional(_) => None,
                Argument::Named(named) => Some(text(named.name.value)),
            };
            return (name, argument_value(argument));
        })
        .collect();
}

fn argument<'a, 'arena>(
    list: &[(Option<String>, &'a Expression<'arena>)],
    position: usize,
    name: &str,
) -> Option<&'a Expression<'arena>> {
    return list
        .iter()
        .find(|(named, _)| return named.as_deref() == Some(name))
        .or_else(|| {
            return list
                .get(position)
                .filter(|(named, _)| return named.is_none());
        })
        .map(|(_, value)| return *value);
}

fn spreads(list: &ArgumentList<'_>) -> bool {
    return list.arguments.iter().any(|argument| {
        return matches!(argument, Argument::Positional(positional) if positional.ellipsis.is_some());
    });
}

pub(crate) fn normalized(path: &str) -> String {
    let mut parts: Vec<&str> = Vec::new();
    for part in path.split('/') {
        match part {
            "" | "." => {}
            ".." => {
                parts.pop();
            }
            other => parts.push(other),
        }
    }
    return parts.join("/");
}

fn joined_path(base: &str, relative: &str) -> String {
    if relative.is_empty() {
        return normalized(base);
    }
    return normalized(&format!("{base}/{relative}"));
}

pub(super) fn concat(left: &Possible, right: &Possible) -> Possible {
    let piece = |value: &Value| {
        return match value {
            Value::Text(text) => Some(text.clone()),
            Value::Int(number) => Some(number.to_string()),
            Value::Null | Value::Bool(false) => Some(String::new()),
            Value::Bool(true) => Some("1".to_owned()),
            _ => None,
        };
    };
    let mut joined = Possible::default();
    for left in left.iter() {
        for right in right.iter() {
            joined.join(match (piece(left), piece(right)) {
                (Some(mut left), Some(right)) => {
                    left.push_str(&right);
                    Possible::of(Value::Text(left))
                }
                _ => Possible::unknown(),
            });
        }
    }
    return joined;
}

fn merged(arrays: &[Possible], renumber: bool) -> Possible {
    let mut result = Possible::of(Value::Array(Vec::new()));
    for array in arrays {
        result = result.map(|left| {
            let Value::Array(base) = left else {
                return Possible::unknown();
            };
            return array.map(|right| {
                let Value::Array(added) = right else {
                    return match right {
                        Value::Null => Possible::of(Value::Array(base.clone())),
                        _ => Possible::unknown(),
                    };
                };
                let mut entries = base.clone();
                for (key, value) in added {
                    let key = match key {
                        Key::Int(_) if renumber => Key::Int(next_index(&entries)),
                        other => other.clone(),
                    };
                    insert(&mut entries, key, value.clone());
                }
                return Possible::of(Value::Array(entries));
            });
        });
    }
    return result;
}

fn list(values: impl Iterator<Item = Possible>) -> Value {
    let mut entries = Vec::new();
    for value in values {
        let key = Key::Int(next_index(&entries));
        entries.push((key, value));
    }
    return Value::Array(entries);
}

fn lookup(container: &Possible, index: &Possible) -> Possible {
    return container.map(|value| {
        let Value::Array(entries) = value else {
            return match value {
                Value::Null => Possible::of(Value::Null),
                _ => Possible::unknown(),
            };
        };
        return index.map(|index| {
            let key = key_of(index);
            let mut found = Possible::default();
            for (present, value) in entries {
                if key == Key::Unknown || *present == Key::Unknown || *present == key {
                    found.join(value.clone());
                }
            }
            if found.is_empty() {
                return Possible::of(Value::Null);
            }
            return found;
        });
    });
}

fn insert_path(entries: &mut Vec<(Key, Possible)>, path: &[Option<Possible>], value: &Possible) {
    let Some((first, rest)) = path.split_first() else {
        return;
    };
    let keys: Vec<Key> = first.as_ref().map_or_else(
        || return vec![Key::Int(next_index(entries))],
        |keys| return keys.iter().map(key_of).collect(),
    );
    for key in keys {
        if rest.is_empty() {
            insert(entries, key, value.clone());
            continue;
        }
        let existing = entries
            .iter()
            .find(|(present, _)| return *present == key)
            .map_or_else(Possible::default, |(_, existing)| return existing.clone());
        let mut nested = existing.map(|alternative| {
            let Value::Array(nested) = alternative else {
                return Possible::of(alternative.clone());
            };
            let mut nested = nested.clone();
            insert_path(&mut nested, rest, value);
            return Possible::of(Value::Array(nested));
        });
        if !nested.arrays().any(|_| return true) {
            let mut fresh = Vec::new();
            insert_path(&mut fresh, rest, value);
            nested.join(Possible::of(Value::Array(fresh)));
        }
        insert(entries, key, nested);
    }
}

fn index_path(value: &Possible, path: &[Possible]) -> Possible {
    let mut current = value.clone();
    for index in path {
        current = lookup(&current, index);
    }
    return current;
}

fn array_function(name: &str, values: &[Possible]) -> Option<Possible> {
    let first = values.first().cloned().unwrap_or_default();
    let second = values.get(1).cloned().unwrap_or_else(Possible::unknown);
    return Some(match name {
        "array_merge" | "array_merge_recursive" => merged(values, true),
        "array_replace" | "array_replace_recursive" => merged(values, false),
        "array_values" => first.map(|value| {
            return match value {
                Value::Array(entries) => {
                    Possible::of(list(entries.iter().map(|(_, value)| return value.clone())))
                }
                _ => Possible::unknown(),
            };
        }),
        "array_keys" if values.len() == 1 => first.map(|value| {
            return match value {
                Value::Array(entries) => Possible::of(list(
                    entries
                        .iter()
                        .map(|(key, _)| return Possible::of(key_value(key))),
                )),
                _ => Possible::unknown(),
            };
        }),
        "array_unique" | "array_filter" if values.len() == 1 => first,
        "implode" | "join" => first.map(|separator| {
            let Value::Text(separator) = separator else {
                return Possible::unknown();
            };
            return second.map(|pieces| {
                let Value::Array(pieces) = pieces else {
                    return Possible::unknown();
                };
                let mut joined = Possible::text("");
                for (position, (_, piece)) in pieces.iter().enumerate() {
                    joined = if position == 0 {
                        concat(&joined, piece)
                    } else {
                        concat(&concat(&joined, &Possible::text(separator)), piece)
                    };
                }
                return joined;
            });
        }),
        "array_fill_keys" => {
            let filled = second;
            first.map(|keys| {
                let Value::Array(keys) = keys else {
                    return Possible::unknown();
                };
                let mut entries = Vec::new();
                for (_, key) in keys {
                    for key in key.iter() {
                        insert(&mut entries, key_of(key), filled.clone());
                    }
                }
                return Possible::of(Value::Array(entries));
            })
        }
        "array_combine" => {
            let combined_values = second;
            first.map(|keys| {
                let Value::Array(keys) = keys else {
                    return Possible::unknown();
                };
                return combined_values.map(|values| {
                    let Value::Array(values) = values else {
                        return Possible::unknown();
                    };
                    if keys.len() != values.len() {
                        return Possible::unknown();
                    }
                    let mut entries = Vec::new();
                    for ((_, key), (_, value)) in keys.iter().zip(values) {
                        for key in key.iter() {
                            insert(&mut entries, key_of(key), value.clone());
                        }
                    }
                    return Possible::of(Value::Array(entries));
                });
            })
        }
        _ => return None,
    });
}

fn path(base: &str, relative: Option<&Possible>) -> Possible {
    let Some(relative) = relative else {
        return Possible::text(base);
    };
    return relative.map(|value| {
        return match value {
            Value::Text(relative) => Possible::of(Value::Text(joined_path(base, relative))),
            _ => Possible::unknown(),
        };
    });
}

impl<'e> Evaluator<'e> {
    pub(crate) fn new(context: &'e Context<'e>, files: &'e HashMap<FileId, &'e File>) -> Self {
        return Self {
            context,
            files,
            table: None,
            by_reference: ByReference::of(context.metadata),
            found: RefCell::new(Vec::new()),
            stack: RefCell::new(Vec::new()),
            calls: RefCell::new(BTreeMap::new()),
            assumed: RefCell::new(BTreeMap::new()),
        };
    }

    pub(crate) fn resolving(self, table: &'e Table) -> Self {
        return Self {
            table: Some(table),
            ..self
        };
    }

    pub(crate) fn assume(&self, class: &str, property: &str, value: Possible) {
        self.assumed
            .borrow_mut()
            .entry((class.to_ascii_lowercase(), property.to_owned()))
            .or_default()
            .join(value);
        self.calls.borrow_mut().clear();
    }

    pub(crate) fn take(&self) -> Vec<Found> {
        return std::mem::take(&mut *self.found.borrow_mut());
    }

    const fn hierarchy(&self) -> Hierarchy<'e> {
        return Hierarchy(self.context.metadata);
    }

    fn is(&self, class: &str, ancestor: &str) -> bool {
        return self.hierarchy().is(class, ancestor);
    }

    fn with_units<R>(
        &self,
        file: &File,
        inspect: impl for<'v, 'ast, 'arena> FnOnce(&View<'v, 'ast, 'arena>) -> R,
    ) -> R {
        return with_analysis(self.context, file, |program, names, analysed| {
            let mut units = Units::default();
            Collector {
                names,
                by_reference: &self.by_reference,
            }
            .walk_program(program, &mut units);
            let view = View {
                units: &units,
                names,
                artifacts: analysed.ok(),
                directory: directory_of(file),
                file: file.file_id(),
            };
            return inspect(&view);
        });
    }

    pub(crate) fn registrations_in(&self, file: &File) {
        self.with_units(file, |view| {
            for unit in &view.units.all {
                let subscriber = unit
                    .method
                    .as_deref()
                    .is_some_and(|method| return method.eq_ignore_ascii_case("subscribe"));
                if unit.registrations.is_empty() || subscriber {
                    continue;
                }
                self.run(view, unit, &Frame::of(unit.owner.as_deref()));
            }
        });
    }

    pub(crate) fn returned(&self, file: &File) -> Possible {
        return self.with_units(file, |view| {
            return view
                .units
                .all
                .first()
                .map_or_else(Possible::unknown, |unit| {
                    return self.run(view, unit, &Frame::default()).returned;
                });
        });
    }

    pub(crate) fn effects_in(&self, file: &File, origin: impl Fn(Option<&str>) -> Option<bool>) {
        self.with_units(file, |view| {
            for (position, unit) in view.units.all.iter().enumerate() {
                if unit.registrations.is_empty() && unit.passes.is_empty() {
                    continue;
                }
                let Some(conditional) = origin(unit.owner.as_deref()) else {
                    continue;
                };
                let before = self.found.borrow().len();
                self.run(view, unit, &Frame::of(unit.owner.as_deref()));
                if conditional || position > 0 && unit.method.is_none() {
                    self.conditioned(before);
                }
            }
        });
    }

    fn conditioned(&self, from: usize) {
        for found in self.found.borrow_mut().iter_mut().skip(from) {
            if let Found::Give { conditional, .. } = found {
                *conditional = true;
            }
        }
    }

    pub(crate) fn call(&self, class: &str, method: &str, frame: Frame) -> Option<Possible> {
        return self
            .invoke(class, method, frame)
            .map(|ran| return ran.returned);
    }

    pub(crate) fn call_state(
        &self,
        class: &str,
        method: &str,
        frame: Frame,
    ) -> Option<(Possible, BTreeMap<String, Possible>)> {
        let ran = self.invoke(class, method, frame)?;
        let properties = ran
            .properties
            .into_iter()
            .filter_map(|(variable, value)| {
                return variable_property(&variable)
                    .map(|property| return (property.to_owned(), value));
            })
            .collect();
        return Some((ran.returned, properties));
    }

    fn invoke(&self, class: &str, method: &str, frame: Frame) -> Option<Ran> {
        let codebase = self.context.metadata;
        let declaring = codebase
            .get_declaring_method_class(class.as_bytes(), method.as_bytes())?
            .to_string();
        let metadata = codebase.get_method(declaring.as_bytes(), method.as_bytes())?;
        let file = *self.files.get(&metadata.span.file_id)?;
        let original = codebase.get_class_like(declaring.as_bytes()).map_or_else(
            || return declaring.clone(),
            |class| return class.original_name.to_string(),
        );
        let invoked: Invoked = (
            original.to_ascii_lowercase(),
            method.to_ascii_lowercase(),
            frame.late.clone(),
            frame.this.clone(),
            frame.arguments.clone(),
            frame.properties.clone(),
        );
        if let Some((ran, found)) = self.calls.borrow().get(&invoked) {
            self.found.borrow_mut().extend(found.iter().cloned());
            return Some(ran.clone());
        }
        let key = (original.to_ascii_lowercase(), method.to_ascii_lowercase());
        if self.stack.borrow().len() >= DEPTH || self.stack.borrow().contains(&key) {
            return None;
        }
        self.stack.borrow_mut().push(key);
        let before = self.found.borrow().len();
        let frame = Frame {
            own: Some(original.clone()),
            ..frame
        };
        let ran = self.with_units(file, |view| {
            let unit = view.units.method(&original, method)?;
            return Some(self.run(view, unit, &frame));
        });
        self.stack.borrow_mut().pop();
        if let Some(ran) = &ran {
            let found = self
                .found
                .borrow()
                .get(before..)
                .map_or_else(Vec::new, <[Found]>::to_vec);
            self.calls
                .borrow_mut()
                .insert(invoked, (ran.clone(), found));
        }
        return ran;
    }

    fn run(&self, view: &View<'_, '_, '_>, unit: &Unit<'_, '_>, frame: &Frame) -> Ran {
        let entry = self.entry(view, unit, frame);
        let mut snapshots: Snapshots = vec![Vec::new(); unit.points];
        let base = Scope {
            view,
            unit,
            frame,
            env: &entry,
        };
        let paths = self.flow(&base, &unit.flow, entry.clone(), Some(&mut snapshots));
        let exit = joined_some(paths.fall.clone(), paths.returns).unwrap_or_default();
        let at = |point: usize| -> &[Env] {
            return snapshots.get(point).map_or(&[], Vec::as_slice);
        };
        for placed in &unit.registrations {
            for env in at(placed.point) {
                self.register(&Scope { env, ..base }, &placed.item);
            }
        }
        for placed in &unit.passes {
            for env in at(placed.point) {
                let scope = Scope { env, ..base };
                if !self.carries(&scope, placed.item) {
                    continue;
                }
                let before = self.found.borrow().len();
                self.value(&scope, placed.item);
                if placed.conditional {
                    self.conditioned(before);
                }
            }
        }
        let mut returned = Possible::default();
        for placed in &unit.returns {
            for env in at(placed.point) {
                returned.join(self.value(&Scope { env, ..base }, placed.item));
            }
        }
        if paths.fall.is_some() {
            returned.join(Possible::of(Value::Null));
        }
        let properties = own_properties(&exit);
        if let Some(this) = &frame.this {
            for (variable, value) in &properties {
                if let Some(property) = variable_property(variable) {
                    self.found.borrow_mut().push(Found::Property {
                        class: this.clone(),
                        property: property.to_owned(),
                        value: value.clone(),
                    });
                }
            }
        }
        return Ran {
            returned,
            properties,
        };
    }

    fn entry(&self, view: &View<'_, '_, '_>, unit: &Unit<'_, '_>, frame: &Frame) -> Env {
        let empty = Env::new();
        let scope = Scope {
            view,
            unit,
            frame,
            env: &empty,
        };
        let mut entry = Env::new();
        for parameter in &unit.parameters {
            let name = variable_name(parameter.variable.name);
            if let Some(value) = self.parameter(&scope, &name) {
                entry.insert(name, value);
            }
        }
        let Some(this) = &frame.this else {
            return entry;
        };
        for (property, value) in &frame.properties {
            entry.insert(property_variable(property), value.clone());
        }
        for variable in &unit.written {
            if entry.contains_key(variable) {
                continue;
            }
            if let Some(property) = variable_property(variable) {
                entry.insert(
                    variable.clone(),
                    self.property(this, property)
                        .unwrap_or_else(Possible::unknown),
                );
            }
        }
        return entry;
    }

    fn carries(&self, scope: &Scope<'_, '_, '_>, call: &Expression<'_>) -> bool {
        let (own, list) = match call.unparenthesized() {
            Expression::Call(Call::Method(call)) => (
                crate::syntax::is_this(call.object.unparenthesized()),
                &call.argument_list,
            ),
            Expression::Call(Call::NullSafeMethod(call)) => (
                crate::syntax::is_this(call.object.unparenthesized()),
                &call.argument_list,
            ),
            Expression::Call(Call::StaticMethod(call)) => (
                matches!(
                    call.class.unparenthesized(),
                    Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_)
                ),
                &call.argument_list,
            ),
            _ => return false,
        };
        return own
            || list.arguments.iter().any(|argument| {
                return holds_builder(&self.value(scope, argument_value(argument)));
            });
    }

    fn decided(&self, scope: &Scope<'_, '_, '_>, condition: &Expression<'_>) -> Option<bool> {
        return match condition.unparenthesized() {
            Expression::UnaryPrefix(prefix)
                if matches!(prefix.operator, UnaryPrefixOperator::Not(_)) =>
            {
                self.decided(scope, prefix.operand)
                    .map(|decided| return !decided)
            }
            Expression::Binary(binary) if matches!(binary.operator, BinaryOperator::And(_)) => {
                match (
                    self.decided(scope, binary.lhs),
                    self.decided(scope, binary.rhs),
                ) {
                    (Some(false), _) | (_, Some(false)) => Some(false),
                    (Some(true), Some(true)) => Some(true),
                    _ => None,
                }
            }
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(identifier) = call.function else {
                    return None;
                };
                let name = text(identifier.value())
                    .trim_start_matches('\\')
                    .to_ascii_lowercase();
                let [argument] = call.argument_list.arguments.as_slice() else {
                    return None;
                };
                let value = self.value(scope, argument_value(argument));
                let checks = |test: fn(&Value) -> bool| {
                    if value
                        .iter()
                        .any(|value| return matches!(value, Value::Unknown))
                    {
                        return None;
                    }
                    if value.iter().all(test) {
                        return Some(true);
                    }
                    return value
                        .iter()
                        .all(|value| return !test(value))
                        .then_some(false);
                };
                match name.as_str() {
                    "is_array" => checks(|value| return matches!(value, Value::Array(_))),
                    "is_string" => checks(|value| return matches!(value, Value::Text(_))),
                    "is_null" => checks(|value| return matches!(value, Value::Null)),
                    _ => None,
                }
            }
            _ => None,
        };
    }

    fn flow(
        &self,
        base: &Scope<'_, '_, '_>,
        nodes: &[Node<'_, '_>],
        env: Env,
        mut snapshots: Option<&mut Snapshots>,
    ) -> Paths {
        let mut paths = Paths::default();
        let mut current = Some(env);
        for node in nodes {
            let Some(env) = current.as_mut() else {
                break;
            };
            match node {
                Node::Write {
                    variable,
                    write,
                    certainty,
                } => {
                    let value = self.written(&Scope { env, ..*base }, variable, write);
                    settle(env, variable, value, *certainty);
                }
                Node::Destructure {
                    source,
                    targets,
                    certainty,
                } => {
                    let scope = Scope { env, ..*base };
                    let source = self.value(&scope, source);
                    let assigned: Vec<(String, Possible)> = targets
                        .iter()
                        .map(|(variable, path)| {
                            let path = self.indexes(&scope, path);
                            return (variable.clone(), index_path(&source, &path));
                        })
                        .collect();
                    for (variable, value) in assigned {
                        settle(env, &variable, value, *certainty);
                    }
                }
                Node::Point(point) => {
                    if let Some(recorded) = snapshots
                        .as_deref_mut()
                        .and_then(|snapshots| return snapshots.get_mut(*point))
                    {
                        record(recorded, env);
                    }
                }
                Node::OwnCall(call) => {
                    let properties = self.own_call(&Scope { env, ..*base }, call);
                    env.extend(properties);
                }
                Node::Jump(jump) => {
                    let Some(env) = current.take() else {
                        break;
                    };
                    match jump {
                        Jump::Return => {
                            paths.returns = joined_some(paths.returns.take(), Some(env));
                        }
                        Jump::Break(level) => paths.breaks.push((*level, env)),
                        Jump::Continue(level) => paths.continues.push((*level, env)),
                        Jump::Exit => {}
                    }
                }
                Node::Branch { arms, exhaustive } => {
                    let mut merged = (!exhaustive).then(|| return env.clone());
                    for arm in arms {
                        if arm.guard.is_some_and(|guard| {
                            return self.decided(&Scope { env, ..*base }, guard) == Some(false);
                        }) {
                            continue;
                        }
                        let out = self.flow(base, &arm.body, env.clone(), snapshots.as_deref_mut());
                        merged = joined_some(merged, out.fall.clone());
                        paths.absorb(out);
                    }
                    current = merged;
                }
                Node::Switch { cases, exhaustive } => {
                    let start = env.clone();
                    let mut carried: Option<Env> = None;
                    let mut out = (!exhaustive).then(|| return start.clone());
                    for case in cases {
                        let entered = joined_env(start.clone(), carried.take().unwrap_or_default());
                        let mut ran = self.flow(base, case, entered, snapshots.as_deref_mut());
                        carried = ran.fall.take();
                        let (broken, continued) = paths.leave(ran);
                        out = joined_some(joined_some(out, broken), continued);
                    }
                    current = joined_some(out, carried);
                }
                Node::Loop { looped, body } => {
                    let before = env.clone();
                    let ran = self.looped(base, *looped, body, &before, snapshots.as_deref_mut());
                    current.clone_from(&ran.fall);
                    paths.absorb(ran);
                }
            }
        }
        paths.fall = current;
        return paths;
    }

    fn looped(
        &self,
        base: &Scope<'_, '_, '_>,
        looped: Option<usize>,
        body: &[Node<'_, '_>],
        before: &Env,
        snapshots: Option<&mut Snapshots>,
    ) -> Paths {
        let mut iterates = false;
        let elements = looped
            .and_then(|position| return base.unit.loops.get(position))
            .map(|looped| {
                let iterated = self.value(
                    &Scope {
                        env: before,
                        ..*base
                    },
                    looped.iterated,
                );
                iterates = always_iterates(&iterated);
                return (looped, bounded(Self::entries(&iterated)));
            });
        let mut head = before.clone();
        for round in 0..=ROUNDS {
            let mut outer = Paths::default();
            let ran = self.iteration(base, elements.as_ref(), body, &head, None);
            let fall = ran.fall.clone();
            let (_, continued) = outer.leave(ran);
            let next = joined_env(
                before.clone(),
                joined_some(fall, continued).unwrap_or_default(),
            );
            if next == head {
                break;
            }
            head = if round == ROUNDS {
                widened(&head, next)
            } else {
                next
            };
        }
        let mut paths = Paths::default();
        let ran = self.iteration(base, elements.as_ref(), body, &head, snapshots);
        let fall = ran.fall.clone();
        let (broken, continued) = paths.leave(ran);
        let after = joined_some(fall, continued);
        let finished = if iterates {
            after
        } else {
            joined_some(Some(head), after)
        };
        paths.fall = joined_some(finished, broken);
        return paths;
    }

    fn iteration(
        &self,
        base: &Scope<'_, '_, '_>,
        elements: Option<&(&Loop<'_, '_>, Vec<(Possible, Possible)>)>,
        body: &[Node<'_, '_>],
        head: &Env,
        mut snapshots: Option<&mut Snapshots>,
    ) -> Paths {
        let Some((looped, elements)) = elements else {
            return self.flow(base, body, head.clone(), snapshots);
        };
        let mut joined = Paths::default();
        for (key, value) in elements {
            let mut bound = head.clone();
            if let Some(name) = &looped.key {
                bound.insert(name.clone(), key.clone());
            }
            for (name, path) in &looped.values {
                let path = self.indexes(&Scope { env: head, ..*base }, path);
                bound.insert(name.clone(), index_path(value, &path));
            }
            let ran = self.flow(base, body, bound, snapshots.as_deref_mut());
            joined.fall = joined_some(joined.fall.take(), ran.fall.clone());
            joined.absorb(ran);
        }
        if elements.is_empty() {
            joined.fall = Some(head.clone());
        }
        return joined;
    }

    fn own_call(&self, scope: &Scope<'_, '_, '_>, call: &Call<'_>) -> Env {
        let (callees, selector, list) = match call {
            Call::Method(call) => (
                self.object_callees(scope, call.object),
                &call.method,
                &call.argument_list,
            ),
            Call::NullSafeMethod(call) => (
                self.object_callees(scope, call.object),
                &call.method,
                &call.argument_list,
            ),
            Call::StaticMethod(call) => (
                self.class_of(scope, call.class)
                    .map(|named| return Self::static_callee(scope, call.class, named))
                    .into_iter()
                    .collect(),
                &call.method,
                &call.argument_list,
            ),
            Call::Function(_) => return Env::new(),
        };
        let (ClassLikeMemberSelector::Identifier(identifier), Some(arguments)) =
            (selector, self.evaluated_arguments(scope, list))
        else {
            return Env::new();
        };
        let method = text(identifier.value);
        let mut properties: Option<Env> = None;
        for callee in callees {
            let frame = Self::frame(scope, &callee, arguments.clone());
            if let Some(ran) = self.invoke(&callee.lookup, &method, frame) {
                properties = joined_some(properties, Some(ran.properties));
            }
        }
        return properties.unwrap_or_default();
    }

    fn object_callees(&self, scope: &Scope<'_, '_, '_>, object: &Expression<'_>) -> Vec<Callee> {
        return self
            .value(scope, object)
            .iter()
            .filter_map(|value| {
                return match value {
                    Value::Object(class) => Some(Self::object_callee(scope, class, true)),
                    _ => None,
                };
            })
            .collect();
    }

    fn object_callee(scope: &Scope<'_, '_, '_>, class: &str, this: bool) -> Callee {
        let late = if this {
            scope.frame.late.clone()
        } else {
            Some(class.to_owned())
        };
        return Callee {
            lookup: late.clone().unwrap_or_else(|| return class.to_owned()),
            late,
            this: Some(class.to_owned()),
            own: this,
        };
    }

    fn static_callee(scope: &Scope<'_, '_, '_>, class: &Expression<'_>, named: String) -> Callee {
        let forwards = matches!(
            class.unparenthesized(),
            Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_)
        );
        let late = if forwards {
            scope.frame.late.clone()
        } else {
            Some(named.clone())
        };
        let this = if forwards {
            scope.frame.this.clone()
        } else {
            None
        };
        let lookup = if matches!(class.unparenthesized(), Expression::Static(_)) {
            late.clone().unwrap_or(named)
        } else {
            named
        };
        return Callee {
            lookup,
            late,
            this,
            own: forwards,
        };
    }

    fn frame(scope: &Scope<'_, '_, '_>, callee: &Callee, arguments: Arguments) -> Frame {
        return Frame {
            own: None,
            late: callee.late.clone(),
            this: callee.this.clone(),
            arguments: Some(arguments),
            properties: if callee.own {
                own_properties(scope.env)
                    .into_iter()
                    .filter_map(|(variable, value)| {
                        return variable_property(&variable)
                            .map(|property| return (property.to_owned(), value));
                    })
                    .collect()
            } else {
                BTreeMap::new()
            },
        };
    }

    fn written(
        &self,
        scope: &Scope<'_, '_, '_>,
        variable: &str,
        write: &Write<'_, '_>,
    ) -> Possible {
        let previous = || return scope.env.get(variable).cloned().unwrap_or_default();
        return match write {
            Write::Assign(value) => self.value(scope, value),
            Write::Merge(value) => merged(&[previous(), self.value(scope, value)], false),
            Write::Concat(value) => concat(&previous(), &self.value(scope, value)),
            Write::Element(path, value) => {
                let path: Vec<Option<Possible>> = path
                    .iter()
                    .map(|index| return index.map(|index| return self.value(scope, index)))
                    .collect();
                let value = value.map_or_else(Possible::unknown, |value| {
                    return self.value(scope, value);
                });
                let mut base = previous();
                if !base.arrays().any(|_| return true) {
                    base.join(Possible::of(Value::Array(Vec::new())));
                }
                base.map(|alternative| {
                    let Value::Array(entries) = alternative else {
                        return Possible::of(alternative.clone());
                    };
                    let mut entries = entries.clone();
                    insert_path(&mut entries, &path, &value);
                    return Possible::of(Value::Array(entries));
                })
            }
            Write::Unknown => Possible::unknown(),
        };
    }

    fn entries(iterated: &Possible) -> Vec<(Possible, Possible)> {
        let mut entries = Vec::new();
        for alternative in iterated.iter() {
            match alternative {
                Value::Array(elements) => {
                    for (key, value) in elements {
                        entries.push((Possible::of(key_value(key)), value.clone()));
                    }
                }
                Value::Null => {}
                _ => entries.push((Possible::unknown(), Possible::unknown())),
            }
        }
        return entries;
    }

    fn indexes(&self, scope: &Scope<'_, '_, '_>, path: &[Index<'_, '_>]) -> Vec<Possible> {
        return path
            .iter()
            .map(|index| {
                return match index {
                    Index::Position(position) => Possible::of(Value::Int(*position)),
                    Index::Key(key) => self.value(scope, key),
                };
            })
            .collect();
    }

    fn parameter(&self, scope: &Scope<'_, '_, '_>, name: &str) -> Option<Possible> {
        let (position, parameter) = scope
            .unit
            .parameters
            .iter()
            .enumerate()
            .find(|(_, parameter)| return variable_name(parameter.variable.name) == name)?;
        let arguments = scope.frame.arguments.as_ref()?;
        if let Some(bound) = arguments.named.get(name) {
            return Some(bound.clone());
        }
        if parameter.ellipsis.is_some() {
            return Some(Possible::of(list(
                arguments.positional.iter().skip(position).cloned(),
            )));
        }
        if let Some(bound) = arguments.positional.get(position) {
            return Some(bound.clone());
        }
        return parameter
            .default_value
            .as_ref()
            .map(|default| return self.value(scope, default.value));
    }

    fn analysed(scope: &Scope<'_, '_, '_>, expression: &Expression<'_>) -> Possible {
        return scope
            .view
            .artifacts
            .and_then(|artifacts| return artifacts.get_expression_type(&expression.span()))
            .map_or_else(Possible::unknown, of_type);
    }

    fn variable(
        &self,
        scope: &Scope<'_, '_, '_>,
        expression: &Expression<'_>,
        name: &str,
    ) -> Possible {
        if name == "this" {
            return scope
                .frame
                .this
                .as_ref()
                .map_or_else(Possible::unknown, |this| {
                    return Possible::of(Value::Object(this.clone()));
                });
        }
        if scope.unit.variables == Variables::Dynamic {
            return Possible::unknown();
        }
        if let Some(value) = scope.env.get(name) {
            return value.clone();
        }
        return self
            .parameter(scope, name)
            .unwrap_or_else(|| return Self::analysed(scope, expression));
    }

    fn class_of(&self, scope: &Scope<'_, '_, '_>, expression: &Expression<'_>) -> Option<String> {
        return match expression.unparenthesized() {
            Expression::Identifier(identifier) => Some(text(scope.view.names.get(identifier))),
            Expression::Self_(_) => scope.frame.own.clone(),
            Expression::Static(_) => scope.frame.late.clone(),
            Expression::Parent(_) => {
                let own = scope.frame.own.as_ref()?;
                let codebase = self.context.metadata;
                let parent = codebase
                    .get_class_like(own.as_bytes())?
                    .direct_parent_class?;
                codebase
                    .get_class_like(parent.as_bytes())
                    .map(|parent| return parent.original_name.to_string())
            }
            other => self.value(scope, other).iter().find_map(|value| {
                return match value {
                    Value::Text(class) | Value::Object(class) => Some(class.clone()),
                    _ => None,
                };
            }),
        };
    }

    fn constant(&self, class: &str, name: &str) -> Option<Possible> {
        let codebase = self.context.metadata;
        let mut current = codebase.get_class_like(class.as_bytes());
        while let Some(metadata) = current {
            if let Some(constant) = metadata.constants.get(&mago_word::word(name.as_bytes())) {
                return constant.inferred_type.as_ref().map(of_atomic);
            }
            current = metadata
                .direct_parent_class
                .and_then(|parent| return codebase.get_class_like(parent.as_bytes()));
        }
        let metadata = codebase.get_class_like(class.as_bytes())?;
        return metadata.all_parent_interfaces.iter().find_map(|interface| {
            return codebase
                .get_class_like(interface.as_bytes())?
                .constants
                .get(&mago_word::word(name.as_bytes()))?
                .inferred_type
                .as_ref()
                .map(of_atomic);
        });
    }

    pub(crate) fn property(&self, class: &str, name: &str) -> Option<Possible> {
        let property = format!("${name}");
        let declared = self
            .context
            .metadata
            .get_declaring_property(class.as_bytes(), property.as_bytes())?;
        let default = declared
            .default_type_metadata
            .as_ref()
            .map(|default| return of_type(&default.type_union));
        let assumed = self
            .assumed
            .borrow()
            .get(&(class.to_ascii_lowercase(), name.to_owned()))
            .cloned();
        return assumed.or(default);
    }

    fn array(&self, scope: &Scope<'_, '_, '_>, elements: &[ArrayElement<'_>]) -> Possible {
        let mut entries: Vec<(Key, Possible)> = Vec::new();
        for element in elements {
            match element {
                ArrayElement::KeyValue(pair) => {
                    let value = self.value(scope, pair.value);
                    for key in self.value(scope, pair.key).iter() {
                        insert(&mut entries, key_of(key), value.clone());
                    }
                }
                ArrayElement::Value(value) => {
                    let key = Key::Int(next_index(&entries));
                    insert(&mut entries, key, self.value(scope, value.value));
                }
                ArrayElement::Variadic(spread) => {
                    for alternative in self.value(scope, spread.value).iter() {
                        let Value::Array(spread) = alternative else {
                            insert(&mut entries, Key::Unknown, Possible::unknown());
                            continue;
                        };
                        for (key, value) in spread {
                            let key = match key {
                                Key::Int(_) => Key::Int(next_index(&entries)),
                                other => other.clone(),
                            };
                            insert(&mut entries, key, value.clone());
                        }
                    }
                }
                ArrayElement::Missing(_) => {}
            }
        }
        return Possible::of(Value::Array(entries));
    }

    fn closure_events(
        scope: &Scope<'_, '_, '_>,
        parameters: &[&FunctionLikeParameter<'_>],
    ) -> Vec<String> {
        let mut found = Vec::new();
        if let Some(hint) = parameters
            .first()
            .and_then(|parameter| return parameter.hint.as_ref())
        {
            hint_classes(
                scope.view.names,
                hint,
                scope.frame.own.as_deref(),
                &mut found,
            );
        }
        return found;
    }

    fn closure(
        scope: &Scope<'_, '_, '_>,
        list: &mago_syntax::cst::FunctionLikeParameterList<'_>,
    ) -> Possible {
        let parameters: Vec<&FunctionLikeParameter<'_>> = list.parameters.iter().collect();
        return Possible::of(Value::Closure {
            within: scope.unit.within.clone(),
            events: Self::closure_events(scope, &parameters),
        });
    }

    fn method_value(
        &self,
        scope: &Scope<'_, '_, '_>,
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
    ) -> Possible {
        let ClassLikeMemberSelector::Identifier(identifier) = selector else {
            return Possible::unknown();
        };
        let method = text(identifier.value);
        return self.value(scope, object).map(|value| {
            return match value {
                Value::Object(class) => Possible::of(Value::Method(Member {
                    class: class.clone(),
                    method: method.clone(),
                })),
                _ => Possible::unknown(),
            };
        });
    }

    fn evaluated_arguments(
        &self,
        scope: &Scope<'_, '_, '_>,
        list: &ArgumentList<'_>,
    ) -> Option<Arguments> {
        if spreads(list) {
            return None;
        }
        let mut arguments = Arguments::default();
        for (name, value) in self::arguments(list) {
            let value = self.value(scope, value);
            match name {
                Some(name) => {
                    arguments.named.insert(name, value);
                }
                None => arguments.positional.push(value),
            }
        }
        return Some(arguments);
    }

    fn inline(
        &self,
        scope: &Scope<'_, '_, '_>,
        callee: &Callee,
        method: &str,
        list: &ArgumentList<'_>,
        call: &Expression<'_>,
    ) -> Possible {
        let Some(arguments) = self.evaluated_arguments(scope, list) else {
            return Self::analysed(scope, call);
        };
        let frame = Self::frame(scope, callee, arguments);
        return self
            .call(&callee.lookup, method, frame)
            .unwrap_or_else(|| return Self::analysed(scope, call));
    }

    fn function_call(
        &self,
        scope: &Scope<'_, '_, '_>,
        call: &mago_syntax::cst::FunctionCall<'_>,
        expression: &Expression<'_>,
    ) -> Possible {
        let Expression::Identifier(identifier) = call.function else {
            return Self::analysed(scope, expression);
        };
        let resolved = text(scope.view.names.get(identifier));
        let local = text(identifier.value())
            .trim_start_matches('\\')
            .to_ascii_lowercase();
        if resolved.eq_ignore_ascii_case(QUEUEABLE) {
            return call.argument_list.arguments.first().map_or_else(
                Possible::unknown,
                |closure| {
                    return self.value(scope, argument_value(closure));
                },
            );
        }
        let values: Vec<Possible> = call
            .argument_list
            .arguments
            .iter()
            .map(|argument| return self.value(scope, argument_value(argument)))
            .collect();
        if spreads(&call.argument_list) {
            return Self::analysed(scope, expression);
        }
        if let Some(array) = array_function(&local, &values) {
            return array;
        }
        let first = values.first().cloned().unwrap_or_default();
        return match local.as_str() {
            "app" | "resolve" if values.len() == 1 => {
                first.map(|value| return self.resolved(value))
            }
            "app_path" => path(APP_DIRECTORY, values.first()),
            "base_path" => path("", values.first()),
            "get_class" if values.is_empty() => scope
                .frame
                .own
                .as_ref()
                .map_or_else(Possible::unknown, |own| return Possible::text(own)),
            "get_class" => first.map(|value| {
                return match value {
                    Value::Object(class) => Possible::text(class),
                    _ => Possible::unknown(),
                };
            }),
            "get_called_class" => scope
                .frame
                .late
                .as_ref()
                .map_or_else(Possible::unknown, |late| return Possible::text(late)),
            _ => Self::analysed(scope, expression),
        };
    }

    fn facade_root(&self, facade: &str) -> Option<Possible> {
        let table = self.table?;
        let classes = table.classes(self.context.metadata, table.accessor(facade)?)?;
        let mut root = Possible::default();
        for class in classes {
            root.join(Possible::of(Value::Object(class)));
        }
        return Some(root);
    }

    fn resolved(&self, value: &Value) -> Possible {
        let Value::Text(abstract_name) = value else {
            return Possible::unknown();
        };
        if abstract_name == EVENTS_BINDING || self.is(abstract_name, DISPATCHER) {
            return Possible::of(Value::Dispatcher);
        }
        if self.hierarchy().exists(abstract_name) {
            return Possible::of(Value::Object(abstract_name.clone()));
        }
        return Possible::unknown();
    }

    fn object_call(
        &self,
        scope: &Scope<'_, '_, '_>,
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        list: &ArgumentList<'_>,
        expression: &Expression<'_>,
    ) -> Possible {
        let ClassLikeMemberSelector::Identifier(identifier) = selector else {
            return Self::analysed(scope, expression);
        };
        let method = text(identifier.value);
        let this = crate::syntax::is_this(object.unparenthesized());
        let receivers = self.value(scope, object);
        return self.call_on(scope, &receivers, &method, this, list, expression);
    }

    fn call_on(
        &self,
        scope: &Scope<'_, '_, '_>,
        receivers: &Possible,
        method: &str,
        this: bool,
        list: &ArgumentList<'_>,
        expression: &Expression<'_>,
    ) -> Possible {
        let first = || {
            return list
                .arguments
                .first()
                .map_or_else(Possible::unknown, |argument| {
                    return self.value(scope, argument_value(argument));
                });
        };
        return receivers.map(|receiver| {
            return match receiver {
                Value::Builder(builder) if method.eq_ignore_ascii_case("needs") => {
                    first().map(|needs| {
                        return Possible::of(Value::Builder(Contextual {
                            needs: match needs {
                                Value::Text(needs) => {
                                    Some(needs.trim_start_matches('\\').to_owned())
                                }
                                _ => None,
                            },
                            ..builder.clone()
                        }));
                    })
                }
                Value::Dispatcher | Value::Builder(_) => Possible::of(Value::Null),
                Value::Object(class)
                    if method.eq_ignore_ascii_case("when") && self.is(class, CONTAINER) =>
                {
                    first().map(|consumers| {
                        return Possible::of(Value::Builder(Contextual {
                            consumers: class_names(consumers),
                            needs: None,
                            receiver: Some(class.clone()),
                        }));
                    })
                }
                Value::Object(class)
                    if (method.eq_ignore_ascii_case("make")
                        || method.eq_ignore_ascii_case("get"))
                        && self.is(class, CONTAINER) =>
                {
                    first().map(|value| return self.resolved(value))
                }
                Value::Object(class)
                    if method.eq_ignore_ascii_case("path") && self.is(class, APPLICATION) =>
                {
                    let relative = list
                        .arguments
                        .first()
                        .map(|argument| return self.value(scope, argument_value(argument)));
                    path(APP_DIRECTORY, relative.as_ref())
                }
                Value::Object(class) => {
                    let callee = Self::object_callee(scope, class, this);
                    self.inline(scope, &callee, method, list, expression)
                }
                _ => Self::analysed(scope, expression),
            };
        });
    }

    fn static_call(
        &self,
        scope: &Scope<'_, '_, '_>,
        class: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        list: &ArgumentList<'_>,
        expression: &Expression<'_>,
    ) -> Possible {
        let (ClassLikeMemberSelector::Identifier(identifier), Some(named)) =
            (selector, self.class_of(scope, class))
        else {
            return Self::analysed(scope, expression);
        };
        let method = text(identifier.value);
        if self.is(&named, ARR) && method.eq_ignore_ascii_case("wrap") {
            return list
                .arguments
                .first()
                .map_or_else(Possible::unknown, |argument| {
                    return self.value(scope, argument_value(argument)).map(|value| {
                        return match value {
                            Value::Array(_) => Possible::of(value.clone()),
                            Value::Null => Possible::of(Value::Array(Vec::new())),
                            other => Possible::of(list_of(other.clone())),
                        };
                    });
                });
        }
        if self.is(&named, EVENT_FACADE) && method.eq_ignore_ascii_case("getFacadeRoot") {
            return Possible::of(Value::Dispatcher);
        }
        if let Some(root) = self.facade_root(&named) {
            return self.call_on(scope, &root, &method, false, list, expression);
        }
        let callee = Self::static_callee(scope, class, named);
        return self.inline(scope, &callee, &method, list, expression);
    }

    fn access(
        &self,
        scope: &Scope<'_, '_, '_>,
        access: &Access<'_>,
        expression: &Expression<'_>,
    ) -> Possible {
        return match access {
            Access::ClassConstant(access) => {
                let ClassLikeConstantSelector::Identifier(constant) = &access.constant else {
                    return Self::analysed(scope, expression);
                };
                let Some(class) = self.class_of(scope, access.class) else {
                    return Self::analysed(scope, expression);
                };
                if constant
                    .value
                    .eq_ignore_ascii_case(crate::syntax::CLASS_CONSTANT)
                {
                    let original = self
                        .context
                        .metadata
                        .get_class_like(class.as_bytes())
                        .map_or(class, |metadata| return metadata.original_name.to_string());
                    return Possible::of(Value::Text(original));
                }
                self.constant(&class, &text(constant.value))
                    .unwrap_or_else(|| return Self::analysed(scope, expression))
            }
            Access::Property(access) => {
                let (true, ClassLikeMemberSelector::Identifier(property), Some(this)) = (
                    crate::syntax::is_this(access.object),
                    &access.property,
                    scope.frame.this.as_ref(),
                ) else {
                    return Self::analysed(scope, expression);
                };
                let name = text(property.value);
                let variable = property_variable(&name);
                let written = scope.env.get(&variable).cloned();
                match (self.property(this, &name), written) {
                    (_, Some(written)) => written,
                    (Some(declared), None) => declared,
                    (None, None) => Self::analysed(scope, expression),
                }
            }
            Access::StaticProperty(access) => {
                let (Variable::Direct(property), Some(class)) =
                    (&access.property, self.class_of(scope, access.class))
                else {
                    return Self::analysed(scope, expression);
                };
                self.property(&class, &variable_name(property.name))
                    .unwrap_or_else(|| return Self::analysed(scope, expression))
            }
            Access::NullSafeProperty(_) => Self::analysed(scope, expression),
        };
    }

    fn first_class(
        &self,
        scope: &Scope<'_, '_, '_>,
        application: &PartialApplication<'_>,
    ) -> Possible {
        return match application {
            PartialApplication::Method(method) => {
                self.method_value(scope, method.object, &method.method)
            }
            PartialApplication::StaticMethod(method) => {
                let (Some(class), ClassLikeMemberSelector::Identifier(identifier)) =
                    (self.class_of(scope, method.class), &method.method)
                else {
                    return Possible::unknown();
                };
                Possible::of(Value::Method(Member {
                    class,
                    method: text(identifier.value),
                }))
            }
            PartialApplication::Function(application) => {
                let Expression::Identifier(identifier) = application.function else {
                    return Possible::unknown();
                };
                let resolved = text(scope.view.names.get(identifier));
                let name = if self.context.metadata.function_exists(resolved.as_bytes()) {
                    resolved
                } else {
                    text(identifier.value()).trim_start_matches('\\').to_owned()
                };
                Possible::of(Value::Function(name))
            }
        };
    }

    fn literal(
        scope: &Scope<'_, '_, '_>,
        literal: &Literal<'_>,
        expression: &Expression<'_>,
    ) -> Possible {
        return match literal {
            Literal::String(string) => string.value.map_or_else(
                || return Self::analysed(scope, expression),
                |value| return Possible::of(Value::Text(text(value))),
            ),
            Literal::Integer(integer) => integer
                .value
                .and_then(|value| return i64::try_from(value).ok())
                .map_or_else(Possible::unknown, |value| {
                    return Possible::of(Value::Int(value));
                }),
            Literal::True(_) => Possible::of(Value::Bool(true)),
            Literal::False(_) => Possible::of(Value::Bool(false)),
            Literal::Null(_) => Possible::of(Value::Null),
            Literal::Float(_) => Self::analysed(scope, expression),
        };
    }

    fn value(&self, scope: &Scope<'_, '_, '_>, expression: &Expression<'_>) -> Possible {
        return match expression {
            Expression::Parenthesized(inner) => self.value(scope, inner.expression),
            Expression::Literal(literal) => Self::literal(scope, literal, expression),
            Expression::Array(array) => self.array(scope, array.elements.as_slice()),
            Expression::LegacyArray(array) => self.array(scope, array.elements.as_slice()),
            Expression::Variable(Variable::Direct(variable)) => {
                self.variable(scope, expression, &variable_name(variable.name))
            }
            Expression::Access(access) => self.access(scope, access, expression),
            Expression::PartialApplication(application)
                if application.is_first_class_callable() =>
            {
                self.first_class(scope, application)
            }
            Expression::ArrayAccess(access) => lookup(
                &self.value(scope, access.array),
                &self.value(scope, access.index),
            ),
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
            {
                concat(
                    &self.value(scope, binary.lhs),
                    &self.value(scope, binary.rhs),
                )
            }
            Expression::Binary(binary)
                if matches!(binary.operator, BinaryOperator::NullCoalesce(_)) =>
            {
                self.value(scope, binary.lhs)
                    .joined(self.value(scope, binary.rhs))
            }
            Expression::Conditional(conditional) => self
                .value(scope, conditional.then.unwrap_or(conditional.condition))
                .joined(self.value(scope, conditional.r#else)),
            Expression::Match(selection) => {
                let mut arms = Possible::default();
                for arm in &selection.arms {
                    let arm = match arm {
                        MatchArm::Expression(arm) => arm.expression,
                        MatchArm::Default(arm) => arm.expression,
                    };
                    arms.join(self.value(scope, arm));
                }
                arms
            }
            Expression::Assignment(assignment) => self.value(scope, assignment.rhs),
            Expression::Closure(closure) => Self::closure(scope, &closure.parameter_list),
            Expression::ArrowFunction(arrow) => Self::closure(scope, &arrow.parameter_list),
            Expression::Instantiation(new) => match new.class.unparenthesized() {
                Expression::AnonymousClass(_) => Self::analysed(scope, expression),
                class => self.class_of(scope, class).map_or_else(
                    || return Self::analysed(scope, expression),
                    |class| return Possible::of(Value::Object(class)),
                ),
            },
            Expression::MagicConstant(MagicConstant::Class(_)) => {
                scope.frame.own.as_ref().map_or_else(
                    || return Self::analysed(scope, expression),
                    |own| return Possible::text(own),
                )
            }
            Expression::MagicConstant(MagicConstant::Directory(_)) => {
                Possible::text(&scope.view.directory)
            }
            Expression::Call(Call::Function(call)) => self.function_call(scope, call, expression),
            Expression::Call(Call::Method(call)) => self.object_call(
                scope,
                call.object,
                &call.method,
                &call.argument_list,
                expression,
            ),
            Expression::Call(Call::NullSafeMethod(call)) => self.object_call(
                scope,
                call.object,
                &call.method,
                &call.argument_list,
                expression,
            ),
            Expression::Call(Call::StaticMethod(call)) => self.static_call(
                scope,
                call.class,
                &call.method,
                &call.argument_list,
                expression,
            ),
            _ => Self::analysed(scope, expression),
        };
    }

    fn dispatcher(
        &self,
        scope: &Scope<'_, '_, '_>,
        receiver: &Receiver<'_, '_>,
        registering: Registering,
    ) -> bool {
        return match receiver {
            Receiver::Object(object) => self.value(scope, object).iter().any(|value| {
                return match (value, registering) {
                    (Value::Dispatcher, Registering::Listen | Registering::Subscribe) => true,
                    (Value::Object(class), Registering::Listen | Registering::Subscribe) => {
                        self.is(class, DISPATCHER)
                    }
                    (Value::Object(class), Registering::WithEvents) => {
                        self.is(class, APPLICATION_BUILDER)
                    }
                    _ => false,
                };
            }),
            Receiver::Class(class) => self.class_of(scope, class).is_some_and(|class| {
                return match registering {
                    Registering::Listen | Registering::Subscribe => self.is(&class, EVENT_FACADE),
                    Registering::DisableDiscovery
                    | Registering::SetDiscoveryPaths
                    | Registering::AddDiscoveryPaths => self.is(&class, EVENT_SERVICE_PROVIDER),
                    Registering::GuessClassNames => self.is(&class, DISCOVER_EVENTS),
                    Registering::Configure => self.is(&class, APPLICATION),
                    Registering::WithEvents | Registering::Give => false,
                };
            }),
        };
    }

    fn give(&self, scope: &Scope<'_, '_, '_>, registration: &Registration<'_, '_>) {
        let Receiver::Object(object) = registration.receiver else {
            return;
        };
        let builders = self.value(scope, object);
        if !holds_builder(&builders) {
            return;
        }
        let span = registration.call;
        self.found.borrow_mut().push(Found::Give {
            file: scope.view.file,
            call: (span.start.offset, span.end.offset),
            builders,
            conditional: false,
        });
    }

    fn register(&self, scope: &Scope<'_, '_, '_>, registration: &Registration<'_, '_>) {
        if registration.registering == Registering::Give {
            self.give(scope, registration);
            return;
        }
        if !self.dispatcher(scope, &registration.receiver, registration.registering) {
            return;
        }
        let list = arguments(registration.arguments);
        let spread = spreads(registration.arguments);
        let given = |position: usize, name: &str| {
            if spread {
                return Some(Possible::unknown());
            }
            return argument(&list, position, name).map(|value| return self.value(scope, value));
        };
        let found = match registration.registering {
            Registering::Listen => Found::Listen {
                events: given(0, "events").unwrap_or_default(),
                listener: given(1, "listener").filter(|listener| {
                    return !listener.contains(&Value::Null) || listener.iter().count() > 1;
                }),
            },
            Registering::Subscribe => Found::Subscribe(given(0, "subscriber").unwrap_or_default()),
            Registering::DisableDiscovery => Found::DisableDiscovery,
            Registering::SetDiscoveryPaths => Found::DiscoveryPaths {
                replaces: true,
                paths: given(0, "paths").unwrap_or_default(),
            },
            Registering::AddDiscoveryPaths => Found::DiscoveryPaths {
                replaces: false,
                paths: given(0, "paths").unwrap_or_default(),
            },
            Registering::Configure => Found::Configured,
            Registering::WithEvents => Found::WithEvents(given(0, "discover")),
            Registering::GuessClassNames => Found::GuessesClassNames,
            Registering::Give => return,
        };
        self.found.borrow_mut().push(found);
    }
}

fn settle(env: &mut Env, variable: &str, value: Possible, certainty: Certainty) {
    let value = match certainty {
        Certainty::Always => value,
        Certainty::Maybe => value.joined(env.get(variable).cloned().unwrap_or_default()),
    };
    env.insert(variable.to_owned(), value);
}

fn always_iterates(iterated: &Possible) -> bool {
    return !iterated.is_empty()
        && iterated.iter().all(|alternative| {
            return matches!(alternative, Value::Array(entries) if !entries.is_empty());
        });
}

fn joined_some(left: Option<Env>, right: Option<Env>) -> Option<Env> {
    return match (left, right) {
        (Some(left), Some(right)) => Some(joined_env(left, right)),
        (left, right) => left.or(right),
    };
}

fn own_properties(env: &Env) -> Env {
    return env
        .iter()
        .filter(|(variable, _)| return variable_property(variable).is_some())
        .map(|(variable, value)| return (variable.clone(), value.clone()))
        .collect();
}

fn record(recorded: &mut Vec<Env>, env: &Env) {
    if recorded.contains(env) {
        return;
    }
    if recorded.len() < BINDINGS {
        recorded.push(env.clone());
        return;
    }
    let collapsed = recorded.drain(..).fold(env.clone(), joined_env);
    recorded.push(collapsed);
}

fn joined_env(mut left: Env, right: Env) -> Env {
    for (variable, value) in right {
        left.entry(variable).or_default().join(value);
    }
    return left;
}

fn widened(settled: &Env, next: Env) -> Env {
    return next
        .into_iter()
        .map(|(variable, value)| {
            if settled.get(&variable) == Some(&value) {
                return (variable, value);
            }
            return (variable, value.joined(Possible::unknown()));
        })
        .collect();
}

fn bounded(entries: Vec<(Possible, Possible)>) -> Vec<(Possible, Possible)> {
    if entries.len() <= BINDINGS {
        return entries;
    }
    let mut key = Possible::default();
    let mut value = Possible::default();
    for (each_key, each_value) in entries {
        key.join(each_key);
        value.join(each_value);
    }
    return vec![(key, value)];
}

fn holds_builder(possible: &Possible) -> bool {
    return possible.iter().any(|value| {
        return match value {
            Value::Builder(_) => true,
            Value::Array(entries) => entries.iter().any(|(_, value)| return holds_builder(value)),
            _ => false,
        };
    });
}

fn class_names(value: &Value) -> Vec<String> {
    return match value {
        Value::Text(class) => vec![class.trim_start_matches('\\').to_owned()],
        Value::Array(entries) => entries
            .iter()
            .flat_map(|(_, element)| return element.iter())
            .flat_map(class_names)
            .collect(),
        _ => Vec::new(),
    };
}

fn list_of(value: Value) -> Value {
    return Value::Array(vec![(Key::Int(0), Possible::of(value))]);
}

pub(crate) type Entries = Vec<(Option<String>, Vec<String>)>;

pub(crate) fn returned_entries(
    context: &Context<'_>,
    files: &HashMap<FileId, &File>,
    class: &str,
    method: &str,
) -> Option<Entries> {
    let returned = Evaluator::new(context, files).call(class, method, Frame::of(Some(class)))?;
    let mut entries: Entries = Vec::new();
    for value in returned.iter() {
        let Value::Array(items) = value else {
            return None;
        };
        for (key, possible) in items {
            let key = match key {
                Key::Text(text) => Some(text.clone()),
                Key::Int(_) => None,
                Key::Unknown => return None,
            };
            let mut texts = Vec::new();
            for item in possible.iter() {
                let Value::Text(text) = item else {
                    return None;
                };
                texts.push(text.clone());
            }
            entries.push((key, texts));
        }
    }
    return Some(entries);
}
