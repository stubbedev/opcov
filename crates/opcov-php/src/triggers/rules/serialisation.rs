use super::{Feature, Framework, Member};
use crate::laravel::serialisation_callers;
use crate::target::Resolution;
use crate::triggers::{Cause, Occasion, Side, Trigger};

pub(super) static FEATURE: Feature = Feature {
    rules: &[chained],
    creators: &[],
    callers: &[],
};

fn chained(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let callers = serialisation_callers(framework.hierarchy, member.class, member.method);
    if callers.is_empty() {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Lifecycle,
        occasions: vec![Occasion::Call {
            side: Side::Instance,
            class: member.class.to_owned(),
            members: callers,
        }],
        resolution: Resolution::Typed,
    }];
}
