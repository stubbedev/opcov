use super::{Base, Created, Creator, Feature};
use crate::triggers::Cause;

const SHOULD_QUEUE: &str = "Illuminate\\Contracts\\Queue\\ShouldQueue";
const BUS_DISPATCHABLE: &str = "Illuminate\\Foundation\\Bus\\Dispatchable";

pub(super) static FEATURE: Feature = Feature {
    rules: &[],
    created: &[Created {
        cause: Cause::Job,
        bases: &[Base::Implements(SHOULD_QUEUE), Base::Uses(BUS_DISPATCHABLE)],
        members: &["handle", "failed"],
    }],
    creators: &[Creator {
        used: BUS_DISPATCHABLE,
        names: None,
    }],
    callers: &[],
};
