use super::{Base, Callee, Caller, Feature, Framework, Hooked, Member};
use crate::hierarchy::Access;
use crate::laravel::descendants;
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

const CONFIGURING: [Hooked; 2] = [
    Hooked {
        requires: &[],
        members: &[
            "signature",
            "name",
            "description",
            "help",
            "hidden",
            "aliases",
        ],
    },
    Hooked {
        requires: &[Base::Implements(ISOLATABLE)],
        members: &["isolated", "isolatedExitCode"],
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
    return run(framework, member.class);
}

pub(super) fn configured(framework: Framework<'_>, class: &str, property: &str) -> Vec<Trigger> {
    if !framework.hierarchy.is(class, COMMAND) {
        return Vec::new();
    }
    let variable = format!("${property}");
    let inherits = |command: &str| {
        return framework
            .codebase()
            .get_declaring_property_class(command.as_bytes(), variable.as_bytes())
            .is_some_and(|declaring| {
                return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
            });
    };
    let reads = |command: &str| {
        return CONFIGURING.iter().any(|hooked| {
            return hooked.members.contains(&property)
                && hooked
                    .requires
                    .iter()
                    .all(|base| return framework.based_on(command, base));
        });
    };
    return std::iter::once(class.to_owned())
        .chain(
            descendants(framework.codebase(), class.as_bytes())
                .into_iter()
                .map(|descendant| return descendant.to_string()),
        )
        .filter(|command| return inherits(command) && reads(command))
        .flat_map(|command| return run(framework, &command))
        .collect();
}

fn run(framework: Framework<'_>, class: &str) -> Vec<Trigger> {
    let Some(name) = framework.hooks.command(class) else {
        return Vec::new();
    };
    return vec![Trigger {
        cause: Cause::Command(name.to_owned()),
        occasions: vec![
            Occasion::Naming {
                channel: Channel::Command,
                event: Event::Class(class.to_owned()),
            },
            Occasion::Naming {
                channel: Channel::Command,
                event: Event::Named(name.to_owned()),
            },
        ],
        resolution: Resolution::Typed,
    }];
}
