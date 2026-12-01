use super::{Feature, Framework, Member, same};
use crate::eloquent::{FACTORY, MAKING, model_factories};
use crate::hierarchy::Access;
use crate::laravel::models as models_of;
use crate::target::Resolution;
use crate::triggers::{Cause, Occasion, Side, Trigger};

const DEFINITION: &str = "definition";
const CONFIGURE: &str = "configure";
const NEW_FACTORY: [&str; 2] = ["new", "times"];
const MODEL_FACTORY: &str = "factory";

pub(super) static FEATURE: Feature = Feature {
    rules: &[factories],
    creators: &[],
    callers: &[],
};

fn names(list: &[&str]) -> Vec<String> {
    return list.iter().map(|name| return (*name).to_owned()).collect();
}

fn factories(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    if member.access != Access::Shared
        || same(member.class, FACTORY)
        || !hierarchy.exists(member.class)
        || !hierarchy.is(member.class, FACTORY)
    {
        return Vec::new();
    }
    let occasions = if same(member.method, DEFINITION) {
        vec![Occasion::Call {
            side: Side::Instance,
            class: member.class.to_owned(),
            members: names(&MAKING),
        }]
    } else if same(member.method, CONFIGURE) {
        let codebase = framework.codebase();
        let mut occasions = vec![Occasion::Call {
            side: Side::Query,
            class: member.class.to_owned(),
            members: names(&NEW_FACTORY),
        }];
        occasions.extend(
            models_of(codebase)
                .into_iter()
                .filter(|model| {
                    return model_factories(codebase, model)
                        .iter()
                        .any(|factory| return hierarchy.is(factory, member.class));
                })
                .map(|model| {
                    return Occasion::Call {
                        side: Side::Query,
                        class: model,
                        members: vec![MODEL_FACTORY.to_owned()],
                    };
                }),
        );
        occasions
    } else {
        return Vec::new();
    };
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions,
        resolution: Resolution::Typed,
    }];
}
