use super::{Feature, Framework, Member, same};
use crate::eloquent::MODEL;
use crate::target::Resolution;
use crate::triggers::{Cause, Channel, Event, Occasion, Side, Trigger};

const PRUNABLE: &str = "Illuminate\\Database\\Eloquent\\Prunable";
const MASS_PRUNABLE: &str = "Illuminate\\Database\\Eloquent\\MassPrunable";
const PRUNE_COMMAND: &str = "Illuminate\\Database\\Console\\PruneCommand";
const PRUNE_NAME: &str = "model:prune";
const PRUNE_WITH_OPTIONS: &str = "model:prune *";
const PRUNABLE_METHOD: &str = "prunable";
const PRUNING_METHOD: &str = "pruning";
const PRUNE_ALL: &str = "pruneAll";
const PRUNE: &str = "prune";

pub(super) static FEATURE: Feature = Feature {
    rules: &[pruning],
    creators: &[],
    callers: &[],
};

fn pruning(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    if !hierarchy.is(member.class, MODEL) && !hierarchy.is_trait(member.class) {
        return Vec::new();
    }
    let prunes = hierarchy.uses_trait(member.class, PRUNABLE);
    let mass_prunes = hierarchy.uses_trait(member.class, MASS_PRUNABLE);
    let instance = if same(member.method, PRUNABLE_METHOD) && (prunes || mass_prunes) {
        vec![PRUNE_ALL.to_owned()]
    } else if same(member.method, PRUNING_METHOD) && prunes {
        vec![PRUNE_ALL.to_owned(), PRUNE.to_owned()]
    } else {
        return Vec::new();
    };
    let naming = |event: Event| {
        return Occasion::Naming {
            channel: Channel::Command,
            event,
        };
    };
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions: vec![
            naming(Event::Class(PRUNE_COMMAND.to_owned())),
            naming(Event::Named(PRUNE_NAME.to_owned())),
            naming(Event::Pattern(PRUNE_WITH_OPTIONS.to_owned())),
            Occasion::Call {
                side: Side::Instance,
                class: member.class.to_owned(),
                members: instance,
            },
        ],
        resolution: Resolution::Typed,
    }];
}
