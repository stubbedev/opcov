use super::{Callee, Caller, Feature, Framework, Member, listed};
use crate::hierarchy::Access;
use crate::target::Resolution;
use crate::triggers::{Cause, Channel, Event, Occasion, Trigger};

const COMMAND: &str = "Illuminate\\Console\\Command";
const COMMAND_MEMBERS: [&str; 1] = ["handle"];

pub(super) static FEATURE: Feature = Feature {
    rules: &[commands],
    created: &[],
    creators: &[],
    callers: &[
        Caller {
            channel: Channel::Command,
            callee: Callee::Method("Illuminate\\Support\\Facades\\Artisan", &["call", "queue"]),
        },
        Caller {
            channel: Channel::Command,
            callee: Callee::Method("Illuminate\\Support\\Facades\\Schedule", &["command"]),
        },
        Caller {
            channel: Channel::Command,
            callee: Callee::Method(COMMAND, &["call", "callSilent", "callSilently"]),
        },
        Caller {
            channel: Channel::Command,
            callee: Callee::Method("Illuminate\\Contracts\\Console\\Kernel", &["call", "queue"]),
        },
        Caller {
            channel: Channel::Command,
            callee: Callee::Method("Illuminate\\Console\\Scheduling\\Schedule", &["command"]),
        },
    ],
};

fn commands(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared
        || !listed(&COMMAND_MEMBERS, member.method)
        || !framework.hierarchy.is(member.class, COMMAND)
    {
        return Vec::new();
    }
    let Some(name) = framework.hooks.command(member.class) else {
        return Vec::new();
    };
    return vec![Trigger {
        cause: Cause::Command(name.to_owned()),
        occasions: vec![
            Occasion::Naming {
                channel: Channel::Command,
                event: Event::Class(member.class.to_owned()),
            },
            Occasion::Naming {
                channel: Channel::Command,
                event: Event::Named(name.to_owned()),
            },
        ],
        resolution: Resolution::Typed,
    }];
}
