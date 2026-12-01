use super::{Callee, Caller, Creator, Feature, Framework, Member};
use crate::hierarchy::Access;
use crate::laravel::{DISPATCHER, EVENT_FACADE, Listened};
use crate::target::Resolution;
use crate::triggers::{Cause, Channel, Creation, Event, Occasion, Trigger};

const EVENT_DISPATCHABLE: &str = "Illuminate\\Foundation\\Events\\Dispatchable";
const DISPATCHES: &[&str] = &["dispatch", "until"];

pub(super) static FEATURE: Feature = Feature {
    rules: &[listeners],
    creators: &[Creator {
        used: EVENT_DISPATCHABLE,
        names: Some(Channel::Event),
    }],
    callers: &[
        Caller {
            channel: Channel::Event,
            callee: Callee::Function("event"),
        },
        Caller {
            channel: Channel::Event,
            callee: Callee::Method(DISPATCHER, DISPATCHES),
        },
        Caller {
            channel: Channel::Event,
            callee: Callee::Method(EVENT_FACADE, DISPATCHES),
        },
    ],
};

fn listeners(_: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    return heard(&member.listens);
}

pub(super) fn function_listeners(framework: Framework<'_>, function: &str) -> Vec<Trigger> {
    let listens: Vec<(Event, Resolution)> = framework
        .listeners
        .function_listened(function)
        .into_iter()
        .map(|(listened, resolution)| return (framework.classified(listened), resolution))
        .collect();
    return heard(&listens);
}

pub(super) fn heard(listens: &[(Event, Resolution)]) -> Vec<Trigger> {
    return listens
        .iter()
        .map(|(event, resolution)| {
            let naming = Occasion::Naming {
                channel: Channel::Event,
                event: event.clone(),
            };
            let occasions = if event.heard_on_creation() {
                vec![Occasion::Creation(Creation::Heard(event.clone())), naming]
            } else {
                vec![naming]
            };
            return Trigger {
                cause: Cause::Listener(event.clone()),
                occasions,
                resolution: *resolution,
            };
        })
        .collect();
}

impl Framework<'_> {
    fn classified(self, listened: Listened) -> Event {
        return match listened {
            Listened::Name(name) => self.codebase().get_class_like(name.as_bytes()).map_or(
                Event::Named(name),
                |class| {
                    return Event::Class(class.original_name.to_string());
                },
            ),
            Listened::Pattern(pattern) => Event::Pattern(pattern),
            Listened::Any => Event::Any,
        };
    }

    pub(super) fn listens(
        self,
        class: &str,
        method: &str,
        access: &Access,
    ) -> Vec<(Event, Resolution)> {
        return self
            .listeners
            .listened(self.codebase(), class, method, access)
            .into_iter()
            .map(|(listened, resolution)| return (self.classified(listened), resolution))
            .collect();
    }

    pub(super) fn heard_as(
        self,
        listens: &[(Event, Resolution)],
        name: &str,
    ) -> Option<Resolution> {
        return listens
            .iter()
            .filter(|(event, _)| return event.hears(self.hierarchy, name))
            .map(|(event, resolution)| {
                return if *event == Event::Any {
                    Resolution::ByName
                } else {
                    *resolution
                };
            })
            .min();
    }
}
