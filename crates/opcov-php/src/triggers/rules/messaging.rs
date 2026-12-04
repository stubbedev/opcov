use mago_codex::visibility::Visibility;

use super::queue::UNIQUE_LOCK;
use super::{Feature, Framework, Member, listed, same};
use crate::eloquent::MODEL;
use crate::facts::real_method;
use crate::laravel::model_event;
use crate::target::Resolution;
use crate::triggers::{At, Cause, Creation, Edge, Items, Occasion, Passing, Side, Trigger};

const MAILABLE: &str = "Illuminate\\Mail\\Mailable";
const NOTIFICATION: &str = "Illuminate\\Notifications\\Notification";
const SHOULD_BROADCAST: &str = "Illuminate\\Contracts\\Broadcasting\\ShouldBroadcast";
const BROADCASTS_EVENTS: &str = "Illuminate\\Database\\Eloquent\\BroadcastsEvents";
const SOFT_DELETES: &str = "Illuminate\\Database\\Eloquent\\SoftDeletes";
const ROUTES_NOTIFICATIONS: &str = "Illuminate\\Notifications\\RoutesNotifications";
const HAS_LOCALE_PREFERENCE: &str = "Illuminate\\Contracts\\Translation\\HasLocalePreference";
const NOTIFICATION_FACADE: &str = "Illuminate\\Support\\Facades\\Notification";
const NOTIFICATION_DISPATCHER: &str = "Illuminate\\Contracts\\Notifications\\Dispatcher";
const MAIL_FACADE: &str = "Illuminate\\Support\\Facades\\Mail";
const MAILER: &str = "Illuminate\\Contracts\\Mail\\Mailer";
const PENDING_MAIL: &str = "Illuminate\\Mail\\PendingMail";
const BROADCAST_FACADE: &str = "Illuminate\\Support\\Facades\\Broadcast";
const BROADCASTER: &str = "Illuminate\\Broadcasting\\Broadcasters\\Broadcaster";
const BROADCAST_MANAGER: &str = "Illuminate\\Broadcasting\\BroadcastManager";
const ROUTE_PREFIX: &str = "routeNotificationFor";
const CHANNEL_PREFIX: &str = "to";
const RECEIVES_BROADCASTS: &str = "receivesBroadcastNotificationsOn";
const PREFERRED_LOCALE: &str = "preferredLocale";
const JOIN: &str = "join";

const NOTIFY: &[&str] = &["notify", "notifyNow"];
const SEND: &[&str] = &["send", "sendNow"];
const TO: &[&str] = &["to"];
const CHANNEL: &[&str] = &["channel"];
const TO_OTHERS: &[&str] = &["toOthers"];
const VIA: &[&str] = &["via"];
const PENDING_BROADCAST: &str = "Illuminate\\Broadcasting\\PendingBroadcast";
const PENDING: [(&str, &[&str]); 2] = [
    ("dontBroadcastToCurrentUser", TO_OTHERS),
    ("broadcastVia", VIA),
];

pub(super) static PASSED: &[&[&str]] = &[SEND, TO, CHANNEL, TO_OTHERS, VIA];

pub(super) static FEATURE: Feature = Feature {
    rules: &[
        created_hooks,
        model_broadcasts,
        notifiables,
        channels,
        pending_broadcasts,
    ],
    creators: &[],
    callers: &[],
};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Caller {
    Outside,
    Inside,
}

struct Hook {
    base: &'static str,
    caller: Caller,
    members: &'static [&'static str],
}

const CREATED: [Hook; 4] = [
    Hook {
        base: MAILABLE,
        caller: Caller::Outside,
        members: &["build", "backoff", "retryUntil", "failed"],
    },
    Hook {
        base: MAILABLE,
        caller: Caller::Inside,
        members: &[
            "headers",
            "envelope",
            "content",
            "attachments",
            "middleware",
            "messageGroup",
            "deduplicationId",
        ],
    },
    Hook {
        base: NOTIFICATION,
        caller: Caller::Outside,
        members: &[
            "via",
            "toMail",
            "toDatabase",
            "toArray",
            "toBroadcast",
            "databaseType",
            "initialDatabaseReadAtValue",
            "shouldSend",
            "afterSending",
            "viaConnections",
            "viaQueues",
            "withDelay",
            "messageGroup",
            "withMessageGroups",
            "deduplicationId",
            "withDeduplicators",
            "middleware",
            "failed",
            "backoff",
            "retryUntil",
            "broadcastOn",
            "broadcastWith",
            "broadcastType",
            "broadcastAs",
        ],
    },
    Hook {
        base: SHOULD_BROADCAST,
        caller: Caller::Outside,
        members: &[
            "broadcastOn",
            "broadcastAs",
            "broadcastWith",
            "broadcastWhen",
            "broadcastConnections",
            "broadcastQueue",
            "shouldBroadcastNow",
            "middleware",
            "failed",
        ],
    },
];

const MODEL_BROADCASTS: [(&str, &str); 5] = [
    ("created", "broadcastCreated"),
    ("updated", "broadcastUpdated"),
    ("deleted", "broadcastDeleted"),
    ("trashed", "broadcastTrashed"),
    ("restored", "broadcastRestored"),
];
const SOFT_DELETE_EVENTS: [&str; 2] = ["trashed", "restored"];
const MODEL_BROADCAST_HOOKS: [Hook; 2] = [
    Hook {
        base: BROADCASTS_EVENTS,
        caller: Caller::Outside,
        members: &["broadcastOn", "broadcastAs", "broadcastWith"],
    },
    Hook {
        base: BROADCASTS_EVENTS,
        caller: Caller::Inside,
        members: &[
            "broadcastConnection",
            "broadcastQueue",
            "broadcastAfterCommit",
            "newBroadcastableEvent",
        ],
    },
];

impl Framework<'_> {
    fn callable_by(self, class: &str, method: &str, caller: Caller) -> bool {
        return real_method(self.codebase(), class, method).is_some_and(|(_, visibility)| {
            return match caller {
                Caller::Outside => visibility == Visibility::Public,
                Caller::Inside => visibility != Visibility::Private,
            };
        });
    }

    fn based(self, class: &str, base: &str) -> bool {
        if self.hierarchy.is_trait(base) {
            return self.hierarchy.uses_trait(class, base);
        }
        return self.hierarchy.exists(base) && self.hierarchy.is(class, base);
    }

    fn hooked_by(self, hooks: &[Hook], class: &str, method: &str) -> bool {
        return hooks.iter().any(|hook| {
            return listed(hook.members, method)
                && self.based(class, hook.base)
                && self.callable_by(class, method, hook.caller);
        });
    }
}

fn custom_channel(method: &str) -> bool {
    return method
        .strip_prefix(CHANNEL_PREFIX)
        .and_then(|rest| return rest.chars().next())
        .is_some_and(char::is_uppercase);
}

fn created(member: &Member<'_>, resolution: Resolution) -> Trigger {
    return Trigger {
        cause: Cause::Message,
        occasions: vec![Occasion::Creation(Creation::Runs {
            class: member.class.to_owned(),
            method: member.method.to_owned(),
        })],
        resolution,
    };
}

fn created_hooks(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let unique_broadcast = framework.based(member.class, SHOULD_BROADCAST)
        && framework.hooked([&UNIQUE_LOCK], member.class, member.method)
        && framework.callable_by(member.class, member.method, Caller::Outside);
    if unique_broadcast || framework.hooked_by(&CREATED, member.class, member.method) {
        return vec![created(member, Resolution::Typed)];
    }
    let channel = framework.based(member.class, NOTIFICATION)
        && custom_channel(member.method)
        && framework.callable_by(member.class, member.method, Caller::Outside);
    if channel {
        return vec![created(member, Resolution::ByName)];
    }
    return Vec::new();
}

fn model_broadcasts(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if !framework.based(member.class, MODEL) || !framework.based(member.class, BROADCASTS_EVENTS) {
        return Vec::new();
    }
    let soft = framework.based(member.class, SOFT_DELETES);
    let fired = |event: &str| return soft || !SOFT_DELETE_EVENTS.contains(&event);
    let events: Vec<String> =
        if framework.hooked_by(&MODEL_BROADCAST_HOOKS, member.class, member.method) {
            MODEL_BROADCASTS
                .iter()
                .map(|(event, _)| return *event)
                .filter(|event| return fired(event))
                .map(str::to_owned)
                .collect()
        } else {
            MODEL_BROADCASTS
                .iter()
                .filter(|(event, method)| return fired(event) && same(method, member.method))
                .filter(|_| {
                    return framework.callable_by(member.class, member.method, Caller::Inside);
                })
                .map(|(event, _)| return (*event).to_owned())
                .collect()
        };
    let Some(event) = model_event(member.class.to_owned(), &events, Resolution::Typed) else {
        return Vec::new();
    };
    let occasions = [(Side::Instance, event.instance), (Side::Query, event.query)]
        .into_iter()
        .filter(|(_, members)| return !members.is_empty())
        .map(|(side, members)| {
            return Occasion::Call {
                side,
                class: event.model.clone(),
                members,
            };
        })
        .collect();
    return vec![Trigger {
        cause: Cause::ModelHook(event.model),
        occasions,
        resolution: event.resolution,
    }];
}

fn passed(class: &str, edge: Edge, members: &[&str], at: At, passed: &str) -> Occasion {
    return Occasion::Passed(Passing {
        class: class.to_owned(),
        edge,
        members: members
            .iter()
            .map(|member| return (*member).to_owned())
            .collect(),
        at,
        passed: passed.to_owned(),
    });
}

fn notifiables(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let notifiable = framework.based(member.class, ROUTES_NOTIFICATIONS);
    let routes = notifiable
        && member
            .method
            .get(..ROUTE_PREFIX.len())
            .is_some_and(|prefix| return same(prefix, ROUTE_PREFIX))
        && member.method.len() > ROUTE_PREFIX.len()
        && framework.callable_by(member.class, member.method, Caller::Inside);
    let receives = notifiable
        && same(member.method, RECEIVES_BROADCASTS)
        && framework.callable_by(member.class, member.method, Caller::Outside);
    let locale = same(member.method, PREFERRED_LOCALE)
        && framework.based(member.class, HAS_LOCALE_PREFERENCE)
        && framework.callable_by(member.class, member.method, Caller::Outside);
    if !routes && !receives && !locale {
        return Vec::new();
    }
    let mut occasions = Vec::new();
    if notifiable {
        occasions.push(Occasion::Call {
            side: Side::Instance,
            class: member.class.to_owned(),
            members: NOTIFY
                .iter()
                .map(|member| return (*member).to_owned())
                .collect(),
        });
        occasions.extend(
            [
                (NOTIFICATION_FACADE, Edge::Class),
                (NOTIFICATION_DISPATCHER, Edge::Object),
            ]
            .into_iter()
            .map(|(sender, edge)| {
                return passed(
                    sender,
                    edge,
                    SEND,
                    At::Argument(0, Items::Each),
                    member.class,
                );
            }),
        );
    }
    if locale {
        occasions.extend(
            [
                (MAIL_FACADE, Edge::Class),
                (MAILER, Edge::Object),
                (PENDING_MAIL, Edge::Object),
            ]
            .into_iter()
            .map(|(mailer, edge)| {
                return passed(
                    mailer,
                    edge,
                    TO,
                    At::Argument(0, Items::Value),
                    member.class,
                );
            }),
        );
    }
    return vec![Trigger {
        cause: Cause::Message,
        occasions,
        resolution: Resolution::Typed,
    }];
}

fn channels(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if !same(member.method, JOIN)
        || !framework.callable_by(member.class, member.method, Caller::Outside)
    {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Message,
        occasions: [
            (BROADCAST_FACADE, Edge::Class),
            (BROADCASTER, Edge::Object),
            (BROADCAST_MANAGER, Edge::Object),
        ]
        .into_iter()
        .map(|(broadcaster, edge)| {
            return passed(
                broadcaster,
                edge,
                CHANNEL,
                At::Argument(1, Items::Value),
                member.class,
            );
        })
        .collect(),
        resolution: Resolution::Typed,
    }];
}

fn pending_broadcasts(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    return PENDING
        .iter()
        .filter(|(hook, _)| {
            return same(hook, member.method)
                && framework.callable_by(member.class, member.method, Caller::Outside);
        })
        .map(|(_, calls)| {
            return Trigger {
                cause: Cause::Message,
                occasions: vec![passed(
                    PENDING_BROADCAST,
                    Edge::Object,
                    calls,
                    At::Origin,
                    member.class,
                )],
                resolution: Resolution::Typed,
            };
        })
        .collect();
}
