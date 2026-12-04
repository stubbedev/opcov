mod attributes;
mod console;
mod eloquent;
mod events;
mod factories;
mod gate;
mod laravel_data;
mod lifecycle;
mod mcp;
mod messaging;
mod models;
mod prune;
mod queue;
mod registrations;
mod relations;
mod requests;
mod serialisation;
mod testing;
mod views;

use std::borrow::Cow;

use mago_codex::metadata::CodebaseMetadata;
use mago_word::ascii_lowercase_word;

use super::{Armed, Channel, Event, Occasion, Occurrence, Passes, Passing, Trigger, any_is};
use crate::facts::{Magic, NEW, RESOURCE_COLLECTION_FACTORY, Reference};
use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::{Hooks, Listeners, Packages, Registrations, descendants};
use crate::routes::RouteTable;
use crate::sites::Calling;
use crate::target::{Kind, Resolution, Target};
use crate::types::Classes;
use crate::views::Catalog;

pub(crate) use eloquent::ScopeCall;
pub(crate) use gate::AbilityCheck;
pub(crate) use laravel_data::DataUse;
pub(crate) use models::ModelUse;
pub(crate) use registrations::Registered;
pub(crate) use requests::{
    COLLECTS_RESOURCES, HANDINGS, Invocation, RULES, Recipient, VALIDATING, invocation, responds,
    returned_rules, routed, validation,
};
pub(crate) use testing::RouteUse;
pub(crate) use views::ViewUse;

static FEATURES: [&Feature; 18] = [
    &attributes::FEATURE,
    &console::FEATURE,
    &eloquent::FEATURE,
    &events::FEATURE,
    &factories::FEATURE,
    &gate::FEATURE,
    &laravel_data::FEATURE,
    &lifecycle::FEATURE,
    &mcp::FEATURE,
    &messaging::FEATURE,
    &prune::FEATURE,
    &queue::FEATURE,
    &registrations::FEATURE,
    &relations::FEATURE,
    &requests::FEATURE,
    &serialisation::FEATURE,
    &testing::FEATURE,
    &views::FEATURE,
];

static PASSING: [&[&[&str]]; 5] = [
    gate::PASSED,
    laravel_data::PASSED,
    mcp::PASSED,
    messaging::PASSED,
    queue::PASSED,
];

static RETURNING: [&[&str]; 1] = [gate::RETURNED];

static FUNCTION_RULES: [FunctionRule; 2] = [
    events::function_listeners,
    registrations::function_registered,
];

type Rule = fn(Framework<'_>, &Member<'_>) -> Vec<Trigger>;

type FunctionRule = fn(Framework<'_>, &str) -> Vec<Trigger>;

struct Feature {
    rules: &'static [Rule],
    creators: &'static [Creator],
    callers: &'static [Caller],
}

enum Base {
    Implements(&'static str),
    Uses(&'static str),
    Extends(&'static str),
}

struct Hooked {
    requires: &'static [Base],
    members: &'static [&'static str],
}

const HANDLE: &str = "handle";
const INVOKE: &str = "__invoke";

struct Creator {
    used: &'static str,
    names: Option<Channel>,
}

enum Callee {
    Function(&'static str),
    Method(&'static str, &'static [&'static str]),
}

struct Caller {
    channel: Channel,
    callee: Callee,
}

struct Member<'m> {
    class: &'m str,
    method: &'m str,
    access: Access,
    listens: Vec<(Event, Resolution)>,
}

const fn same(name: &str, wanted: &str) -> bool {
    return name.eq_ignore_ascii_case(wanted);
}

fn listed(list: &[&str], wanted: &str) -> bool {
    return list.iter().any(|name| return same(name, wanted));
}

pub(crate) fn returns(method: &str) -> bool {
    return RETURNING
        .iter()
        .any(|methods| return listed(methods, method));
}

pub(crate) fn passes(member: &str) -> bool {
    return PASSING
        .iter()
        .flat_map(|lists| return lists.iter())
        .any(|members| return listed(members, member))
        || registrations::passes(member);
}

fn creators() -> impl Iterator<Item = &'static Creator> {
    return FEATURES
        .iter()
        .flat_map(|feature| return feature.creators.iter());
}

fn callers() -> impl Iterator<Item = &'static Caller> {
    return FEATURES
        .iter()
        .flat_map(|feature| return feature.callers.iter());
}

fn forwarded<'r>(member: &'r str, receivers: &'r Classes, calling: Calling) -> Vec<Occurrence<'r>> {
    return vec![Occurrence::Forwarded {
        member,
        receivers,
        calling,
    }];
}

#[derive(Clone, Copy)]
pub(crate) struct Framework<'c> {
    hierarchy: Hierarchy<'c>,
    hooks: &'c Hooks,
    listeners: &'c Listeners,
    views: &'c Catalog,
    registrations: &'c Registrations,
    routes: &'c RouteTable,
    packages: &'c Packages,
    changed: Option<&'c [(u32, u32)]>,
}

impl<'c> Framework<'c> {
    pub(crate) const fn new(
        codebase: &'c CodebaseMetadata,
        hooks: &'c Hooks,
        listeners: &'c Listeners,
        views: &'c Catalog,
        registrations: &'c Registrations,
        routes: &'c RouteTable,
        packages: &'c Packages,
    ) -> Self {
        return Self {
            hierarchy: Hierarchy(codebase),
            hooks,
            listeners,
            views,
            registrations,
            routes,
            packages,
            changed: None,
        };
    }

    pub(crate) const fn hierarchy(self) -> Hierarchy<'c> {
        return self.hierarchy;
    }

    const fn codebase(self) -> &'c CodebaseMetadata {
        return self.hierarchy.codebase();
    }

    fn based_on(self, class: &str, base: &Base) -> bool {
        return match base {
            Base::Implements(interface) => self
                .codebase()
                .class_implements(class.as_bytes(), interface.as_bytes()),
            Base::Uses(used) => self.hierarchy.uses_trait(class, used),
            Base::Extends(parent) => {
                self.hierarchy.exists(parent) && self.hierarchy.is(class, parent)
            }
        };
    }

    fn hooked<'h>(
        self,
        hooks: impl IntoIterator<Item = &'h Hooked>,
        class: &str,
        method: &str,
    ) -> bool {
        return hooks.into_iter().any(|hooked| {
            return listed(hooked.members, method)
                && hooked
                    .requires
                    .iter()
                    .all(|base| return self.based_on(class, base));
        });
    }

    fn entry_method<'m>(self, class: &str, method: &'m str) -> &'m str {
        let invoked = same(method, INVOKE)
            && self
                .codebase()
                .get_declaring_method_class(class.as_bytes(), HANDLE.as_bytes())
                .is_none();
        return if invoked { HANDLE } else { method };
    }

    pub(crate) fn target_triggers(self, target: &Target) -> Vec<Trigger> {
        return self.target_triggers_changed(target, None);
    }

    pub(crate) fn target_triggers_changed(
        self,
        target: &Target,
        changed: Option<&'c [(u32, u32)]>,
    ) -> Vec<Trigger> {
        let framework = self.changed(changed);
        return match (target.kind, target.class.as_deref()) {
            (Kind::Method, Some(class)) => framework.triggers_changed(class, &target.member),
            (Kind::Function, None) => FUNCTION_RULES
                .iter()
                .flat_map(|rule| return rule(framework, &target.member))
                .collect(),
            (Kind::View, None) => views::rendered(framework, &target.member),
            (Kind::Property, Some(class)) => console::configured(framework, class, &target.member),
            _ => Vec::new(),
        };
    }

    pub(crate) const fn changed(self, changed: Option<&'c [(u32, u32)]>) -> Self {
        return Self { changed, ..self };
    }

    pub(crate) fn triggers(self, class: &str, method: &str) -> Vec<Trigger> {
        return self.changed(None).triggers_changed(class, method);
    }

    fn triggers_changed(self, class: &str, method: &str) -> Vec<Trigger> {
        let access = self.hierarchy.access(Kind::Method, class, method);
        let listens = self.listens(class, method, &access);
        let member = Member {
            class,
            method,
            access,
            listens,
        };
        return FEATURES
            .iter()
            .flat_map(|feature| return feature.rules.iter())
            .flat_map(|rule| return rule(self, &member))
            .collect();
    }

    fn creates(self, creator: &Creator, class: &str, method: &str) -> bool {
        let method = ascii_lowercase_word(method.as_bytes());
        return self.hierarchy.uses_trait(class, creator.used)
            && self
                .codebase()
                .get_class_like(creator.used.as_bytes())
                .is_some_and(|metadata| return metadata.methods.contains(&method));
    }

    fn creator_methods(self, creator: &Creator) -> impl Iterator<Item = String> {
        return self
            .codebase()
            .get_class_like(creator.used.as_bytes())
            .into_iter()
            .flat_map(|metadata| return metadata.methods.iter())
            .map(|method| return method.to_string());
    }

    fn named<'r>(
        self,
        names: &'r [String],
        objects: &[String],
        called: impl Fn(&Callee) -> Option<Resolution>,
    ) -> Vec<Occurrence<'r>> {
        let mut channels: Vec<(Channel, Resolution)> = Vec::new();
        for caller in callers() {
            let Some(resolution) = called(&caller.callee) else {
                continue;
            };
            match channels
                .iter_mut()
                .find(|(channel, _)| return *channel == caller.channel)
            {
                Some((_, kept)) => *kept = (*kept).min(resolution),
                None => channels.push((caller.channel, resolution)),
            }
        }
        let mut found = Vec::new();
        for (channel, resolution) in channels {
            if !channel.names_objects() || objects.is_empty() {
                found.push(Occurrence::Named {
                    channel,
                    names: Cow::Borrowed(names),
                    resolution,
                });
                continue;
            }
            let mut dispatched = names.to_vec();
            dispatched.extend_from_slice(objects);
            found.push(Occurrence::Named {
                channel,
                names: Cow::Owned(dispatched),
                resolution,
            });
            let held: Vec<String> = objects
                .iter()
                .flat_map(|object| return descendants(self.codebase(), object.as_bytes()))
                .map(|class| return class.to_string())
                .collect();
            if !held.is_empty() {
                found.push(Occurrence::Named {
                    channel,
                    names: Cow::Owned(held),
                    resolution: resolution.max(Resolution::ByName),
                });
            }
        }
        return found;
    }

    fn named_by_method<'r>(
        self,
        member: &str,
        receivers: &Classes,
        names: &'r [String],
        objects: &[String],
    ) -> Vec<Occurrence<'r>> {
        return self.named(names, objects, |callee| {
            return match callee {
                Callee::Method(class, methods) if listed(methods, member) => {
                    any_is(self.hierarchy, receivers, class)
                }
                Callee::Method(..) | Callee::Function(_) => None,
            };
        });
    }

    fn creations(self, member: &str, receivers: &Classes) -> Vec<Occurrence<'static>> {
        let mut created: Vec<String> = Vec::new();
        let mut found = Vec::new();
        for creator in creators() {
            let by: Vec<String> = receivers
                .known()
                .iter()
                .filter(|class| return self.creates(creator, class, member))
                .cloned()
                .collect();
            if by.is_empty() {
                continue;
            }
            if let Some(channel) = creator.names {
                found.push(Occurrence::Named {
                    channel,
                    names: Cow::Owned(by.clone()),
                    resolution: Resolution::Typed,
                });
            }
            created.extend(by);
        }
        if !created.is_empty() {
            created.sort();
            created.dedup();
            found.push(Occurrence::Created(Cow::Owned(created)));
        }
        return found;
    }

    pub(crate) fn occurrences(self, reference: &Reference) -> Vec<Occurrence<'_>> {
        let mut found = self.referenced(reference);
        found.extend(self.handed(reference));
        return found;
    }

    fn referenced(self, reference: &Reference) -> Vec<Occurrence<'_>> {
        return match reference {
            Reference::Function {
                candidates,
                names,
                objects,
            } => self.named(names, objects, |callee| {
                return match callee {
                    Callee::Function(function)
                        if candidates
                            .iter()
                            .any(|candidate| return same(candidate, function)) =>
                    {
                        Some(Resolution::Typed)
                    }
                    Callee::Function(_) | Callee::Method(..) => None,
                };
            }),
            Reference::Method {
                member,
                receivers,
                query,
                names,
                objects,
                ..
            } => std::iter::once(Occurrence::Called {
                member,
                calling: Calling::Object,
                receivers,
                query,
            })
            .chain(self.named_by_method(member, receivers, names, objects))
            .collect(),
            Reference::Static {
                member,
                receivers,
                names,
                objects,
                ..
            } => std::iter::once(Occurrence::Called {
                member,
                calling: Calling::Class,
                receivers,
                query: receivers,
            })
            .chain(self.named_by_method(member, receivers, names, objects))
            .chain(self.creations(member, receivers))
            .collect(),
            Reference::New { classes, .. } => {
                vec![Occurrence::Created(Cow::Borrowed(classes.known()))]
            }
            Reference::Property {
                member, receivers, ..
            }
            | Reference::Magic {
                magic: Magic::Get,
                member: Some(member),
                receivers,
                ..
            } => vec![Occurrence::Read { member, receivers }],
            Reference::Magic {
                magic: Magic::Call,
                member: Some(member),
                receivers,
                ..
            } => forwarded(member, receivers, Calling::Object),
            Reference::Magic {
                magic: Magic::CallStatic,
                member: Some(member),
                receivers,
                ..
            } => forwarded(member, receivers, Calling::Class),
            Reference::Constant { .. }
            | Reference::ClassConstant { .. }
            | Reference::Any { .. }
            | Reference::Magic { .. }
            | Reference::Handed { .. }
            | Reference::Responded(_)
            | Reference::Ruled { .. } => Vec::new(),
            Reference::Eloquent(implied) => vec![Occurrence::Implied(implied)],
            Reference::Tested(tested) => testing::occurrences(self, tested),
            Reference::Passed {
                member,
                receivers,
                calling,
                arguments,
                arity,
                within,
                origin,
            } => vec![Occurrence::Passed(Passes {
                member,
                receivers,
                calling: *calling,
                arguments,
                arity: *arity,
                within: within.as_deref(),
                origin: origin.as_ref(),
            })],
        };
    }

    pub(crate) fn gated(self, armed: &Armed) -> (Vec<String>, Vec<String>) {
        let mut needles = Vec::new();
        let mut seeds = Vec::new();
        for occasion in armed.occasions() {
            if let Occasion::Model(model) = occasion {
                needles.extend(model.needles(self.codebase()));
                seeds.push(model.seed().to_owned());
            }
        }
        return (needles, seeds);
    }

    pub(crate) fn needles(self, armed: &Armed) -> Vec<String> {
        let mut needles = Vec::new();
        for occasion in armed.occasions() {
            needles.extend(self.lifecycle_needles(occasion));
            match occasion {
                Occasion::Creation(_) => {
                    needles.push(NEW.to_owned());
                    needles.push(RESOURCE_COLLECTION_FACTORY.to_owned());
                    for creator in creators() {
                        needles.extend(self.creator_methods(creator));
                    }
                }
                Occasion::Meets { .. } | Occasion::Model(_) => {}
                Occasion::Call { members, .. } | Occasion::Passed(Passing { members, .. }) => {
                    needles.extend(members.iter().cloned());
                }
                Occasion::Scope(call) => needles.push(call.name().to_owned()),
                Occasion::Ability(_) => needles.extend(AbilityCheck::needles()),
                Occasion::Data(data) => needles.extend(data.needles(self.codebase())),
                Occasion::View(view) => needles.extend(view.needles()),
                Occasion::Requested(_) => needles.extend(RouteUse::needles()),
                Occasion::Registered(registered) => {
                    needles.extend(Self::registered_needles(registered));
                }
                Occasion::Naming { channel, .. } => {
                    for caller in callers().filter(|caller| return caller.channel == *channel) {
                        match &caller.callee {
                            Callee::Function(function) => needles.push((*function).to_owned()),
                            Callee::Method(_, methods) => {
                                needles.extend(
                                    methods.iter().map(|method| return (*method).to_owned()),
                                );
                            }
                        }
                    }
                    for creator in
                        creators().filter(|creator| return creator.names == Some(*channel))
                    {
                        needles.extend(self.creator_methods(creator));
                    }
                }
            }
        }
        return needles;
    }
}
