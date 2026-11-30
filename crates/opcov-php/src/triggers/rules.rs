mod console;
mod eloquent;
mod events;
mod queue;

use std::borrow::Cow;

use mago_codex::metadata::CodebaseMetadata;
use mago_word::ascii_lowercase_word;

use super::{Armed, Cause, Channel, Creation, Event, Occasion, Occurrence, Trigger, any_is};
use crate::facts::{NEW, Reference};
use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::{Hooks, Listeners};
use crate::sites::Calling;
use crate::target::{Kind, Resolution};
use crate::types::Classes;

pub(crate) use eloquent::ScopeCall;

static FEATURES: [&Feature; 4] = [
    &console::FEATURE,
    &eloquent::FEATURE,
    &events::FEATURE,
    &queue::FEATURE,
];

type Rule = fn(Framework<'_>, &Member<'_>) -> Vec<Trigger>;

struct Feature {
    rules: &'static [Rule],
    created: &'static [Created],
    creators: &'static [Creator],
    callers: &'static [Caller],
}

enum Base {
    Implements(&'static str),
    Uses(&'static str),
}

struct Created {
    cause: Cause,
    bases: &'static [Base],
    members: &'static [&'static str],
}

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

#[derive(Clone, Copy)]
pub(crate) struct Framework<'c> {
    hierarchy: Hierarchy<'c>,
    hooks: &'c Hooks,
    listeners: &'c Listeners,
}

impl<'c> Framework<'c> {
    pub(crate) const fn new(
        codebase: &'c CodebaseMetadata,
        hooks: &'c Hooks,
        listeners: &'c Listeners,
    ) -> Self {
        return Self {
            hierarchy: Hierarchy(codebase),
            hooks,
            listeners,
        };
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
        };
    }

    fn created(self, member: &Member<'_>) -> impl Iterator<Item = Trigger> {
        let shared = member.access == Access::Shared;
        return FEATURES
            .iter()
            .flat_map(|feature| return feature.created.iter())
            .filter(move |entry| {
                return shared
                    && listed(entry.members, member.method)
                    && entry
                        .bases
                        .iter()
                        .any(|base| return self.based_on(member.class, base));
            })
            .map(|entry| {
                return Trigger {
                    cause: entry.cause.clone(),
                    occasions: vec![Occasion::Creation(Creation::Runs)],
                    resolution: Resolution::Typed,
                };
            });
    }

    pub(crate) fn triggers(self, class: &str, method: &str) -> Vec<Trigger> {
        let access = self.hierarchy.access(Kind::Method, class, method);
        let listens = self.listens(class, method, &access);
        let member = Member {
            class,
            method,
            access,
            listens,
        };
        return self
            .created(&member)
            .chain(
                FEATURES
                    .iter()
                    .flat_map(|feature| return feature.rules.iter())
                    .flat_map(|rule| return rule(self, &member)),
            )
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

    fn named(
        names: &[String],
        called: impl Fn(&Callee) -> Option<Resolution>,
    ) -> Vec<Occurrence<'_>> {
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
        return channels
            .into_iter()
            .map(|(channel, resolution)| {
                return Occurrence::Named {
                    channel,
                    names: Cow::Borrowed(names),
                    resolution,
                };
            })
            .collect();
    }

    fn named_by_method<'r>(
        self,
        member: &str,
        receivers: &Classes,
        names: &'r [String],
    ) -> Vec<Occurrence<'r>> {
        return Self::named(names, |callee| {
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
        return match reference {
            Reference::Function { candidates, names } => Self::named(names, |callee| {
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
            } => std::iter::once(Occurrence::Called {
                member,
                calling: Calling::Object,
                receivers,
                query,
            })
            .chain(self.named_by_method(member, receivers, names))
            .collect(),
            Reference::Static {
                member,
                receivers,
                names,
                ..
            } => std::iter::once(Occurrence::Called {
                member,
                calling: Calling::Class,
                receivers,
                query: receivers,
            })
            .chain(self.named_by_method(member, receivers, names))
            .chain(self.creations(member, receivers))
            .collect(),
            Reference::New { classes, .. } => {
                vec![Occurrence::Created(Cow::Borrowed(classes.known()))]
            }
            Reference::Constant { .. }
            | Reference::ClassConstant { .. }
            | Reference::Property { .. }
            | Reference::Any { .. }
            | Reference::Magic { .. } => Vec::new(),
        };
    }

    pub(crate) fn needles(self, armed: &Armed) -> Vec<String> {
        let mut needles = Vec::new();
        for occasion in armed.occasions() {
            match occasion {
                Occasion::Creation(_) => {
                    needles.push(NEW.to_owned());
                    for creator in creators() {
                        needles.extend(self.creator_methods(creator));
                    }
                }
                Occasion::Call { members, .. } => needles.extend(members.iter().cloned()),
                Occasion::Scope(call) => needles.push(call.name().to_owned()),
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
