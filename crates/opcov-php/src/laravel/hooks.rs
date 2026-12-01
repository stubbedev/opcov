use std::collections::{BTreeMap, BTreeSet};

use mago_names::ResolvedNames;
use mago_syntax::cst::{
    ArgumentList, Array, ArrayElement, AttributeList, Class, ClassLikeMemberSelector, Enum,
    Expression, LegacyArray, Method, MethodCall, NullSafeMethodCall, PartialArgument, Program,
    Property, PropertyItem, Sequence, StaticMethodCall, Trait,
};
use mago_syntax::walker::Walker;

mod queue;

use super::event_closures::{self, EventClosures};
use super::fired::{self, Fired};
use super::gate::{self, Gate};
use super::model_registrations::{self, ModelRegistrations};
use super::packages::{self, McpRegistrations};
use super::registrations;
use super::requests::{self, Requests};
use super::routing::{self, RouteScript};
use super::testing::{self, PestBindings};
use super::units::registering;
use crate::eloquent;
use crate::hierarchy::Access;
use crate::narrowing::{self, Objects};
use crate::syntax::{argument_value, class_constant, string_literal};
use crate::target::Resolution;
use crate::views::{self, ViewHooks};
use queue::Queued;
pub(crate) use queue::{Listed, Made};

const OBSERVE: &[u8] = b"observe";
const OBSERVED_BY: &str = "Illuminate\\Database\\Eloquent\\Attributes\\ObservedBy";
const AS_COMMAND: &str = "Symfony\\Component\\Console\\Attribute\\AsCommand";
const DISPATCHES_EVENTS: &[u8] = b"$dispatchesEvents";
const SIGNATURE: &[u8] = b"$signature";
const NAME: &[u8] = b"$name";
const RESOLVE_RELATION: &[u8] = b"resolveRelationUsing";

const CREATING: Calls = Calls {
    instance: &["save", "saveOrFail", "push"],
    query: &[
        "create",
        "forceCreate",
        "firstOrCreate",
        "updateOrCreate",
        "createOrFirst",
        "createMany",
        "save",
        "saveMany",
    ],
};
const UPDATING: Calls = Calls {
    instance: &[
        "save",
        "saveOrFail",
        "update",
        "updateOrFail",
        "push",
        "touch",
        "increment",
        "decrement",
    ],
    query: &["updateOrCreate", "save", "saveMany"],
};
const DELETING: Calls = Calls {
    instance: &["delete", "deleteOrFail", "forceDelete"],
    query: &["destroy"],
};
const FORCE_DELETING: Calls = Calls {
    instance: &["forceDelete"],
    query: &["forceDestroy"],
};
const RESTORING: Calls = Calls {
    instance: &["restore"],
    query: &[],
};
const REPLICATING: Calls = Calls {
    instance: &["replicate"],
    query: &[],
};
const RETRIEVED: Calls = Calls {
    instance: &["refresh"],
    query: &eloquent::RETRIEVING,
};
const MODEL_EVENTS: [(&str, &[Calls]); 15] = [
    ("retrieved", &[RETRIEVED]),
    ("creating", &[CREATING]),
    ("created", &[CREATING]),
    ("updating", &[UPDATING]),
    ("updated", &[UPDATING]),
    ("saving", &[CREATING, UPDATING]),
    ("saved", &[CREATING, UPDATING]),
    ("deleting", &[DELETING]),
    ("deleted", &[DELETING]),
    ("trashed", &[DELETING]),
    ("forceDeleting", &[FORCE_DELETING]),
    ("forceDeleted", &[FORCE_DELETING]),
    ("restoring", &[RESTORING]),
    ("restored", &[RESTORING]),
    ("replicating", &[REPLICATING]),
];

#[derive(Debug, Clone, Copy)]
pub(crate) struct Calls {
    pub(crate) instance: &'static [&'static str],
    pub(crate) query: &'static [&'static str],
}

fn calls_of(event: &str) -> Option<&'static [Calls]> {
    return MODEL_EVENTS
        .iter()
        .find(|(name, _)| return *name == event)
        .map(|(_, calls)| return *calls);
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub(crate) enum Listening {
    #[default]
    Absent,
    Registers,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, serde::Serialize, serde::Deserialize)]
enum Name {
    Literal(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, serde::Serialize, serde::Deserialize)]
struct RelationResolver {
    model: Option<String>,
    name: Name,
}

#[derive(Debug, Clone, Default, serde::Serialize, serde::Deserialize)]
pub(crate) struct Hooks {
    observers: BTreeSet<(String, String)>,
    closures: BTreeMap<(String, String), BTreeSet<String>>,
    dispatched: BTreeSet<(String, String, String)>,
    commands: BTreeMap<String, String>,
    listening: Listening,
    registrations: registrations::Collected,
    relation_resolvers: BTreeSet<RelationResolver>,
    queue: Queued,
    gate: Gate,
    models: ModelRegistrations,
    views: ViewHooks,
    requests: Requests,
    routes: RouteScript,
    pest: PestBindings,
    mcp: McpRegistrations,
    fired: Fired,
    objects: Objects,
    event_closures: EventClosures,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ModelEvent {
    pub(crate) model: String,
    pub(crate) instance: Vec<String>,
    pub(crate) query: Vec<String>,
    pub(crate) resolution: Resolution,
}

pub(crate) fn model_event_names() -> impl Iterator<Item = &'static str> {
    return MODEL_EVENTS.iter().map(|(name, _)| return *name);
}

pub(crate) fn model_event(
    model: String,
    events: &[String],
    resolution: Resolution,
) -> Option<ModelEvent> {
    let calls: Vec<Calls> = events
        .iter()
        .filter_map(|event| return calls_of(event))
        .flatten()
        .copied()
        .collect();
    let collect = |side: fn(&Calls) -> &'static [&'static str]| {
        let mut names: Vec<String> = calls
            .iter()
            .flat_map(|calls| return side(calls).iter())
            .map(|name| return (*name).to_owned())
            .collect();
        names.sort();
        names.dedup();
        return names;
    };
    let event = ModelEvent {
        model,
        instance: collect(|calls| return calls.instance),
        query: collect(|calls| return calls.query),
        resolution,
    };
    return (!event.instance.is_empty() || !event.query.is_empty()).then_some(event);
}

fn lower(text: &str) -> String {
    return text.to_ascii_lowercase();
}

impl Hooks {
    pub(crate) fn extend(&mut self, other: Self) {
        self.observers.extend(other.observers);
        for (owner, events) in other.closures {
            self.closures.entry(owner).or_default().extend(events);
        }
        self.dispatched.extend(other.dispatched);
        for (class, name) in other.commands {
            self.commands.entry(class).or_insert(name);
        }
        if other.listening == Listening::Registers {
            self.listening = Listening::Registers;
        }
        self.registrations.extend(other.registrations);
        self.relation_resolvers.extend(other.relation_resolvers);
        self.queue.extend(other.queue);
        self.gate.extend(other.gate);
        self.models.extend(other.models);
        self.routes.extend(other.routes);
        self.pest.extend(other.pest);
        self.views.extend(other.views);
        self.requests.extend(other.requests);
        self.mcp.extend(other.mcp);
        self.fired.extend(other.fired);
        self.objects.extend(other.objects);
    }

    pub(crate) const fn event_closures(&self) -> &EventClosures {
        return &self.event_closures;
    }

    pub(crate) const fn objects(&self) -> &Objects {
        return &self.objects;
    }

    pub(crate) const fn fired(&self) -> &Fired {
        return &self.fired;
    }

    pub(crate) fn dispatched_by(
        &self,
        listened: impl Fn(&str) -> Option<Resolution>,
    ) -> Vec<(String, String, Resolution)> {
        return self
            .dispatched
            .iter()
            .filter_map(|(model, event, event_class)| {
                return listened(event_class)
                    .map(|resolution| return (model.clone(), event.clone(), resolution));
            })
            .collect();
    }

    pub(crate) fn observed_models(&self, class: &str, access: &Access) -> Vec<String> {
        if *access != Access::Shared {
            return Vec::new();
        }
        let class_key = lower(class);
        return self
            .observers
            .iter()
            .filter(|(observer, _)| return lower(observer) == class_key)
            .map(|(_, model)| return model.clone())
            .collect();
    }

    pub(crate) const fn mcp(&self) -> &McpRegistrations {
        return &self.mcp;
    }

    pub(crate) const fn requests(&self) -> &Requests {
        return &self.requests;
    }

    pub(crate) const fn views(&self) -> &ViewHooks {
        return &self.views;
    }

    pub(crate) const fn models(&self) -> &ModelRegistrations {
        return &self.models;
    }

    pub(crate) const fn pest(&self) -> &PestBindings {
        return &self.pest;
    }

    pub(crate) const fn routes(&self) -> &RouteScript {
        return &self.routes;
    }

    pub(crate) const fn gate(&self) -> &Gate {
        return &self.gate;
    }

    pub(crate) const fn queue(&self) -> &Queued {
        return &self.queue;
    }

    pub(crate) const fn registrations(&self) -> &registrations::Collected {
        return &self.registrations;
    }

    pub(crate) fn relations_naming(&self, name: &str) -> Vec<(Option<String>, Resolution)> {
        return self
            .relation_resolvers
            .iter()
            .filter_map(|resolver| {
                let sure = match &resolver.name {
                    Name::Literal(named) => (named == name).then_some(Resolution::Typed)?,
                    Name::Unknown => Resolution::ByName,
                };
                return Some((resolver.model.clone(), sure));
            })
            .collect();
    }

    pub(crate) const fn registers_listeners(&self) -> bool {
        return matches!(self.listening, Listening::Registers);
    }

    pub(crate) fn model_events(
        &self,
        class: &str,
        method: &str,
        access: &Access,
        listened: impl Fn(&str) -> Option<Resolution>,
    ) -> Vec<ModelEvent> {
        let (class_key, method_key) = (lower(class), lower(method));
        let observed = self
            .observed_models(class, access)
            .into_iter()
            .map(|model| return (model, vec![method.to_owned()], Resolution::Typed));
        let closures = self
            .closures
            .iter()
            .filter(|((owner, registering), _)| {
                return lower(owner) == class_key && lower(registering) == method_key;
            })
            .map(|((owner, _), events)| {
                return (
                    owner.clone(),
                    events.iter().cloned().collect::<Vec<_>>(),
                    Resolution::Typed,
                );
            });
        let dispatched = self
            .dispatched_by(listened)
            .into_iter()
            .map(|(model, event, resolution)| return (model, vec![event], resolution));
        return observed
            .chain(closures)
            .chain(dispatched)
            .filter_map(|(model, events, resolution)| {
                return model_event(model, &events, resolution);
            })
            .collect();
    }

    pub(crate) fn command(&self, class: &str) -> Option<&str> {
        return self
            .commands
            .iter()
            .find(|(command, _)| return command.eq_ignore_ascii_case(class))
            .map(|(_, name)| return name.as_str());
    }
}

#[derive(Default)]
pub(crate) struct Collecting {
    pub(crate) hooks: Hooks,
    classes: Vec<Option<String>>,
    method: Option<String>,
}

pub(crate) struct Collector<'n, 'arena> {
    pub(crate) names: &'n ResolvedNames<'arena>,
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn command_name(signature: &str) -> Option<String> {
    let name: String = signature
        .trim()
        .chars()
        .take_while(|character| return !character.is_whitespace() && *character != '{')
        .collect();
    return (!name.is_empty()).then_some(name);
}

impl Collector<'_, '_> {
    fn classes(&self, expression: &Expression<'_>, current: Option<&str>) -> Vec<String> {
        let elements = match expression {
            Expression::Array(Array { elements, .. })
            | Expression::LegacyArray(LegacyArray { elements, .. }) => elements,
            Expression::Self_(_) | Expression::Static(_) => {
                return current.map_or_else(Vec::new, |class| return vec![class.to_owned()]);
            }
            other => return class_constant(self.names, other).into_iter().collect(),
        };
        return elements
            .iter()
            .filter_map(|element| {
                return match element {
                    ArrayElement::Value(value) => Some(value.value),
                    ArrayElement::KeyValue(pair) => Some(pair.value),
                    ArrayElement::Variadic(_) | ArrayElement::Missing(_) => None,
                };
            })
            .flat_map(|value| return self.classes(value, current))
            .collect();
    }

    fn arguments<'a>(arguments: &'a ArgumentList<'a>) -> impl Iterator<Item = &'a Expression<'a>> {
        return arguments.arguments.iter().map(argument_value);
    }

    fn attributes(
        &self,
        lists: &Sequence<'_, AttributeList<'_>>,
        class: &str,
        collecting: &mut Collecting,
    ) {
        for attribute in lists.iter().flat_map(|list| return list.attributes.iter()) {
            let name = text(self.names.get(&attribute.name));
            let values = attribute
                .argument_list
                .iter()
                .flat_map(|list| return list.arguments.iter())
                .filter_map(|argument| {
                    return match argument {
                        PartialArgument::Positional(positional) => Some(positional.value),
                        PartialArgument::Named(named) => Some(named.value),
                        PartialArgument::NamedPlaceholder(_)
                        | PartialArgument::Placeholder(_)
                        | PartialArgument::VariadicPlaceholder(_) => None,
                    };
                });
            if name.eq_ignore_ascii_case(OBSERVED_BY) {
                for observer in values.flat_map(|value| return self.classes(value, Some(class))) {
                    collecting
                        .hooks
                        .observers
                        .insert((observer, class.to_owned()));
                }
            } else if name.eq_ignore_ascii_case(AS_COMMAND)
                && let Some(command) = values
                    .take(1)
                    .find_map(string_literal)
                    .and_then(|value| return command_name(&value))
            {
                collecting.hooks.commands.insert(class.to_owned(), command);
            }
        }
    }

    fn first_argument<'a>(arguments: &'a ArgumentList<'a>) -> Option<&'a Expression<'a>> {
        return arguments.arguments.first().map(argument_value);
    }

    fn name_of(arguments: &ArgumentList<'_>) -> Name {
        return Self::first_argument(arguments)
            .and_then(string_literal)
            .map_or(Name::Unknown, Name::Literal);
    }

    fn relation_resolver(
        model: Option<String>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        collecting: &mut Collecting,
    ) {
        let ClassLikeMemberSelector::Identifier(selector) = selector else {
            return;
        };
        if selector.value.eq_ignore_ascii_case(RESOLVE_RELATION) {
            collecting
                .hooks
                .relation_resolvers
                .insert(RelationResolver {
                    model,
                    name: Self::name_of(arguments),
                });
        }
    }

    fn registering(selector: &ClassLikeMemberSelector<'_>, collecting: &mut Collecting) {
        if let ClassLikeMemberSelector::Identifier(identifier) = selector
            && registering(identifier.value).is_some()
        {
            collecting.hooks.listening = Listening::Registers;
        }
    }

    fn enter(
        &self,
        name: &mago_syntax::cst::LocalIdentifier<'_>,
        collecting: &mut Collecting,
    ) -> String {
        let class = text(self.names.resolve(name).unwrap_or(name.value));
        collecting.classes.push(Some(class.clone()));
        return class;
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_program(&self, program: &'ast Program<'arena>, collecting: &mut Collecting) {
        collecting.hooks.gate = gate::collect(self.names, program);
        collecting.hooks.models = model_registrations::collect(self.names, program);
        collecting.hooks.routes = routing::collect(self.names, program);
        collecting.hooks.pest = testing::collect_pest(self.names, program);
        collecting.hooks.registrations = registrations::collect(self.names, program);
        collecting.hooks.views = views::collect(self.names, program);
        collecting.hooks.requests = requests::collect(self.names, program);
        collecting.hooks.mcp = packages::collect(self.names, program);
        collecting.hooks.fired = fired::collect(self.names, program);
        collecting.hooks.objects = narrowing::collect(self.names, program);
        collecting.hooks.event_closures = event_closures::collect(self.names, program);
    }

    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        let name = self.enter(&class.name, collecting);
        self.attributes(&class.attribute_lists, &name, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collecting: &mut Collecting) {
        self.enter(&used.name, collecting);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, collecting: &mut Collecting) {
        self.enter(&enumeration.name, collecting);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = Some(text(method.name.value));
        if let Some(Some(class)) = collecting.classes.last() {
            collecting.hooks.queue.collect(self.names, class, method);
        }
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = None;
    }

    fn walk_in_property(&self, property: &'ast Property<'arena>, collecting: &mut Collecting) {
        let (Property::Plain(plain), Some(Some(class))) =
            (property, collecting.classes.last().cloned())
        else {
            return;
        };
        for item in &plain.items {
            let PropertyItem::Concrete(concrete) = item else {
                continue;
            };
            let variable = concrete.variable.name;
            if variable == DISPATCHES_EVENTS {
                let (Expression::Array(Array { elements, .. })
                | Expression::LegacyArray(LegacyArray { elements, .. })) = concrete.value
                else {
                    continue;
                };
                for element in elements {
                    let ArrayElement::KeyValue(pair) = element else {
                        continue;
                    };
                    if let (Some(event), Some(event_class)) = (
                        string_literal(pair.key),
                        class_constant(self.names, pair.value),
                    ) {
                        collecting
                            .hooks
                            .dispatched
                            .insert((class.clone(), event, event_class));
                    }
                }
            } else if (variable == SIGNATURE || variable == NAME)
                && let Some(command) =
                    string_literal(concrete.value).and_then(|value| return command_name(&value))
            {
                if variable == SIGNATURE {
                    collecting.hooks.commands.insert(class.clone(), command);
                } else {
                    collecting
                        .hooks
                        .commands
                        .entry(class.clone())
                        .or_insert(command);
                }
            }
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        Self::registering(&call.method, collecting);
        collecting.hooks.queue.method_call(self.names, call);
        Self::relation_resolver(None, &call.method, &call.argument_list, collecting);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        Self::registering(&call.method, collecting);
        Self::relation_resolver(None, &call.method, &call.argument_list, collecting);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        Self::registering(&call.method, collecting);
        collecting
            .hooks
            .queue
            .schedule(self.names, &call.method, &call.argument_list);
        let ClassLikeMemberSelector::Identifier(selector) = &call.method else {
            return;
        };
        let current = collecting.classes.last().cloned().flatten();
        let special = matches!(call.class, Expression::Self_(_) | Expression::Static(_));
        let model = match call.class {
            Expression::Identifier(identifier) => Some(text(self.names.get(identifier))),
            Expression::Self_(_) | Expression::Static(_) => current.clone(),
            _ => None,
        };
        Self::relation_resolver(model.clone(), &call.method, &call.argument_list, collecting);
        let Some(model) = model else {
            return;
        };
        if selector.value.eq_ignore_ascii_case(OBSERVE) {
            for observer in Self::arguments(&call.argument_list)
                .flat_map(|argument| return self.classes(argument, current.as_deref()))
            {
                collecting.hooks.observers.insert((observer, model.clone()));
            }
            return;
        }
        let event = text(selector.value);
        if let (true, Some(method), Some(_)) =
            (special, collecting.method.clone(), calls_of(&event))
        {
            collecting
                .hooks
                .closures
                .entry((model, method))
                .or_default()
                .insert(event);
        }
    }
}
