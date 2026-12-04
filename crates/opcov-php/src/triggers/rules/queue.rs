use std::collections::BTreeMap;

use super::{
    Base, Callee, Caller, Creator, Feature, Framework, HANDLE, Hooked, Member, events, same,
};
use crate::hierarchy::Access;
use crate::laravel::{Listed, Made, declared_return, named_objects};
use crate::target::Resolution;
use crate::triggers::{
    At, Cause, Channel, Creation, Edge, Event, Items, Occasion, Passing, Trigger,
};

pub(super) const SHOULD_QUEUE: &str = "Illuminate\\Contracts\\Queue\\ShouldQueue";
const SHOULD_BE_UNIQUE: &str = "Illuminate\\Contracts\\Queue\\ShouldBeUnique";
const PREPARES_FOR_DISPATCH: &str = "Illuminate\\Contracts\\Queue\\PreparesForDispatch";
pub(super) const BUS_DISPATCHABLE: &str = "Illuminate\\Foundation\\Bus\\Dispatchable";
const QUEUEABLE: &str = "Illuminate\\Bus\\Queueable";
const PENDING_DISPATCH: &str = "Illuminate\\Foundation\\Bus\\PendingDispatch";
const WRAPPED: [&str; 3] = [
    "Illuminate\\Mail\\Mailable",
    "Illuminate\\Notifications\\Notification",
    "Illuminate\\Contracts\\Broadcasting\\ShouldBroadcast",
];
const TELESCOPE: &str = "Laravel\\Telescope\\TelescopeApplicationServiceProvider";
const MIDDLEWARE: &str = "middleware";
const TAGS: &str = "tags";
const SCHEDULED: &[&str] = &["job"];
const THROUGH: &str = "through";
const THROUGHS: &[&str] = &[THROUGH];

pub(super) static PASSED: &[&[&str]] = &[THROUGHS];

pub(super) const UNIQUE_LOCK: Hooked = Hooked {
    requires: &[Base::Implements(SHOULD_BE_UNIQUE)],
    members: &["uniqueId", "uniqueFor", "uniqueVia"],
};

const JOB_HOOKS: [Hooked; 4] = [
    Hooked {
        requires: &[],
        members: &[HANDLE],
    },
    Hooked {
        requires: &[Base::Implements(SHOULD_QUEUE)],
        members: &[
            "failed",
            MIDDLEWARE,
            "displayName",
            "tries",
            "backoff",
            "retryUntil",
            "queue",
            "messageGroup",
            "deduplicationId",
            "debounceId",
            "debounceVia",
        ],
    },
    Hooked {
        requires: &[Base::Implements(SHOULD_BE_UNIQUE)],
        members: &["displayName"],
    },
    Hooked {
        requires: &[Base::Implements(PREPARES_FOR_DISPATCH)],
        members: &["prepareForDispatch"],
    },
];

const LISTENER_HOOKS: [Hooked; 1] = [Hooked {
    requires: &[],
    members: &[
        "shouldQueue",
        "viaConnection",
        "viaQueue",
        "withDelay",
        "backoff",
        "retryUntil",
        "tries",
        "messageGroup",
        "deduplicator",
        "deduplicationId",
        MIDDLEWARE,
        "debounceId",
        "debounceVia",
        "failed",
    ],
}];

const TAGGED: Hooked = Hooked {
    requires: &[Base::Implements(SHOULD_QUEUE)],
    members: &[TAGS],
};

pub(super) static FEATURE: Feature = Feature {
    rules: &[jobs, queued_listeners, middleware, passed_through],
    creators: &[Creator {
        used: BUS_DISPATCHABLE,
        names: None,
    }],
    callers: &[
        Caller {
            channel: Channel::Job,
            callee: Callee::Method("Illuminate\\Console\\Scheduling\\Schedule", SCHEDULED),
        },
        Caller {
            channel: Channel::Job,
            callee: Callee::Method("Illuminate\\Support\\Facades\\Schedule", SCHEDULED),
        },
    ],
};

impl Framework<'_> {
    fn queue_hooked(self, hooks: &[Hooked], class: &str, method: &str) -> bool {
        let tagged = same(method, TAGS) && self.hierarchy.exists(TELESCOPE);
        return self.hooked(
            hooks
                .iter()
                .chain([&UNIQUE_LOCK])
                .chain(tagged.then_some(&TAGGED)),
            class,
            method,
        );
    }

    fn listened_anywhere(self, class: &str) -> Vec<(Event, Resolution)> {
        let mut heard: BTreeMap<Event, Resolution> = BTreeMap::new();
        let methods = self
            .codebase()
            .get_class_like(class.as_bytes())
            .into_iter()
            .flat_map(|metadata| return metadata.declaring_method_ids.keys());
        for method in methods {
            for (event, resolution) in self.listens(class, &method.as_str_lossy(), &Access::Shared)
            {
                heard
                    .entry(event)
                    .and_modify(|kept| *kept = (*kept).min(resolution))
                    .or_insert(resolution);
            }
        }
        return heard.into_iter().collect();
    }

    fn bus_job(self, class: &str) -> bool {
        if self.based_on(class, &Base::Uses(BUS_DISPATCHABLE))
            || self.hooks.queue().scheduled(class)
        {
            return true;
        }
        return self.based_on(class, &Base::Implements(SHOULD_QUEUE))
            && !WRAPPED.iter().any(|wrapper| {
                return self.hierarchy.exists(wrapper) && self.hierarchy.is(class, wrapper);
            })
            && self.listened_anywhere(class).is_empty();
    }

    fn middleware_classes(self, listed: &Listed) -> Vec<String> {
        let (class, method) = match listed {
            Listed::Class(class) => return vec![class.clone()],
            Listed::Made { class, method } => (class, method),
        };
        let declared: Vec<String> = self
            .codebase()
            .get_method(class.as_bytes(), method.as_bytes())
            .and_then(declared_return)
            .into_iter()
            .flat_map(named_objects)
            .map(|object| {
                return if object.is_this {
                    class.clone()
                } else {
                    object.name.to_string()
                };
            })
            .collect();
        if !declared.is_empty() {
            return declared;
        }
        let Some(declaring) = self
            .codebase()
            .get_declaring_method_class(class.as_bytes(), method.as_bytes())
        else {
            return Vec::new();
        };
        let declaring = declaring.to_string();
        return match self.hooks.queue().made_by(&declaring, method) {
            Some(Made::Called) => vec![class.clone()],
            Some(Made::Declaring) => vec![declaring],
            None => Vec::new(),
        };
    }

    fn runs_listed(self, listed: &Listed, runs: &Creation) -> bool {
        return self.middleware_classes(listed).iter().any(|class| {
            return self.hierarchy.exists(class) && runs.creates(self.hierarchy, class);
        });
    }
}

fn jobs(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hook = framework.entry_method(member.class, member.method);
    if member.access != Access::Shared
        || !framework.bus_job(member.class)
        || !framework.queue_hooked(&JOB_HOOKS, member.class, hook)
    {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Job,
        occasions: vec![
            Occasion::Creation(Creation::Runs {
                class: member.class.to_owned(),
                method: member.method.to_owned(),
            }),
            Occasion::Naming {
                channel: Channel::Job,
                event: Event::Class(member.class.to_owned()),
            },
        ],
        resolution: Resolution::Typed,
    }];
}

fn queued_listeners(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared
        || !framework.based_on(member.class, &Base::Implements(SHOULD_QUEUE))
        || !framework.queue_hooked(&LISTENER_HOOKS, member.class, member.method)
    {
        return Vec::new();
    }
    return events::heard(&framework.listened_anywhere(member.class));
}

fn runs_handle(member: &Member<'_>) -> Option<Creation> {
    if member.access != Access::Shared || !same(member.method, HANDLE) {
        return None;
    }
    return Some(Creation::Runs {
        class: member.class.to_owned(),
        method: HANDLE.to_owned(),
    });
}

fn middleware(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let Some(runs) = runs_handle(member) else {
        return Vec::new();
    };
    return framework
        .hooks
        .queue()
        .middleware()
        .filter(|(_, listed)| return framework.runs_listed(listed, &runs))
        .flat_map(|(holder, _)| return framework.triggers(holder, MIDDLEWARE))
        .collect();
}

fn passed_through(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let Some(runs) = runs_handle(member) else {
        return Vec::new();
    };
    if !framework
        .hooks
        .queue()
        .passed_through()
        .any(|listed| return framework.runs_listed(listed, &runs))
    {
        return Vec::new();
    }
    let occasions = [PENDING_DISPATCH, QUEUEABLE]
        .into_iter()
        .flat_map(|class| {
            return [Items::Each, Items::Value].map(|items| {
                return Occasion::Passed(Passing {
                    class: class.to_owned(),
                    edge: Edge::Object,
                    members: vec![THROUGH.to_owned()],
                    at: At::Argument(0, items),
                    passed: member.class.to_owned(),
                });
            });
        })
        .collect();
    return vec![Trigger {
        cause: Cause::Job,
        occasions,
        resolution: Resolution::Typed,
    }];
}
