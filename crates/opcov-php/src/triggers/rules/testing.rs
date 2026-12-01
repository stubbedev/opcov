use std::collections::BTreeMap;

use super::{Feature, Framework, Member};
use crate::laravel::testing::{Tested, request_members};
use crate::routes::Route;
use crate::target::{Kind, Resolution, Target};
use crate::triggers::{Cause, Occasion, Occurrence, Trigger};

pub(super) static FEATURE: Feature = Feature {
    rules: &[requested],
    creators: &[],
    callers: &[],
};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct RouteUse {
    routes: Vec<Route>,
}

impl RouteUse {
    pub(crate) fn reached(&self, occurrence: &Occurrence<'_>) -> Option<Resolution> {
        let Occurrence::Requested(selected) = occurrence else {
            return None;
        };
        return self
            .routes
            .iter()
            .filter_map(|route| return selected.get(route).copied())
            .min();
    }

    pub(crate) fn needles() -> impl Iterator<Item = String> {
        return request_members().map(str::to_owned);
    }
}

fn requested(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let target = Target {
        kind: Kind::Method,
        class: Some(member.class.to_owned()),
        member: member.method.to_owned(),
    };
    let mut routes: Vec<Route> = framework
        .routes
        .entering(&target)
        .iter()
        .map(|entry| return entry.route.clone())
        .collect();
    routes.sort();
    routes.dedup();
    if routes.is_empty() {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Request,
        occasions: vec![Occasion::Requested(RouteUse { routes })],
        resolution: Resolution::Typed,
    }];
}

pub(super) fn occurrences(framework: Framework<'_>, tested: &Tested) -> Vec<Occurrence<'static>> {
    let Tested::Requested(requested) = tested else {
        return Vec::new();
    };
    if requested.sent(framework.hierarchy) != Some(Resolution::Typed) {
        return Vec::new();
    }
    let selected: BTreeMap<Route, Resolution> = requested.selected(framework.routes);
    return vec![Occurrence::Requested(selected)];
}
