use super::{Base, Callee, Caller, Feature, Framework, Hooked, Member};
use crate::hierarchy::Access;
use crate::target::Resolution;
use crate::triggers::{Cause, Channel, Event, Occasion, Trigger};

pub(super) const COMMAND: &str = "Illuminate\\Console\\Command";
const ISOLATABLE: &str = "Illuminate\\Contracts\\Console\\Isolatable";
const PROMPTS_FOR_MISSING_INPUT: &str = "Illuminate\\Contracts\\Console\\PromptsForMissingInput";

const COMMAND_HOOKS: [Hooked; 3] = [
    Hooked {
        requires: &[],
        members: &["handle", "isHidden", "initialize", "interact"],
    },
    Hooked {
        requires: &[Base::Implements(ISOLATABLE)],
        members: &["isolatableId", "isolationLockExpiresAt"],
    },
    Hooked {
        requires: &[Base::Implements(PROMPTS_FOR_MISSING_INPUT)],
        members: &[
            "promptForMissingArgumentsUsing",
            "afterPromptingForMissingArguments",
        ],
    },
];

pub(super) static FEATURE: Feature = Feature {
    rules: &[commands],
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
        Caller {
            channel: Channel::Command,
            callee: Callee::Method(
                "Illuminate\\Foundation\\Testing\\Concerns\\InteractsWithConsole",
                &["artisan"],
            ),
        },
    ],
};

fn commands(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hook = framework.entry_method(member.class, member.method);
    if member.access != Access::Shared
        || !framework.hierarchy.is(member.class, COMMAND)
        || !framework.hooked(&COMMAND_HOOKS, member.class, hook)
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
