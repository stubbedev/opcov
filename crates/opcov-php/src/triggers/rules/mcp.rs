use super::models::declares;
use super::{Feature, Framework, Member, listed};
use crate::facts::CONSTRUCTOR;
use crate::hierarchy::Access;
use crate::target::{Kind, Resolution};
use crate::triggers::{At, Cause, Edge, Items, Occasion, Passing, Trigger};

const SERVER: &str = "Laravel\\Mcp\\Server";
const PRIMITIVE: &str = "Laravel\\Mcp\\Server\\Primitive";
const REGISTRARS: [(&str, Edge); 2] = [
    ("Laravel\\Mcp\\Facades\\Mcp", Edge::Class),
    ("Laravel\\Mcp\\Server\\Registrar", Edge::Object),
];
const REGISTERS: [&str; 2] = ["web", "local"];
const SERVER_CLASS: usize = 1;
const SERVER_HOOKS: &[&str] = &[
    CONSTRUCTOR,
    "start",
    "boot",
    "handle",
    "createContext",
    "handleMessage",
    "runMethodHandle",
    "handleInitializeMessage",
    "generateSessionId",
];
const PRIMITIVE_HOOKS: &[&str] = &[
    CONSTRUCTOR,
    "eligibleForRegistration",
    "shouldRegister",
    "handle",
    "name",
    "title",
    "description",
    "meta",
    "toArray",
    "toMethodCall",
    "annotations",
    "schema",
    "outputSchema",
    "uri",
    "mimeType",
    "uriTemplate",
    "arguments",
    "complete",
];

pub(super) static PASSED: &[&[&str]] = &[&REGISTERS];

pub(super) static FEATURE: Feature = Feature {
    rules: &[registered],
    creators: &[],
    callers: &[],
};

fn listing(framework: Framework<'_>, class: &str, method: &str) -> Vec<(String, Resolution)> {
    let hierarchy = framework.hierarchy;
    return framework
        .packages
        .listed()
        .filter_map(|(server, listed)| {
            if listed
                .classes
                .iter()
                .any(|primitive| return declares(hierarchy, primitive, class, Some(method)))
            {
                return Some((server.to_owned(), Resolution::Typed));
            }
            return listed
                .open
                .then(|| return (server.to_owned(), Resolution::ByName));
        })
        .collect();
}

impl Framework<'_> {
    pub(crate) fn mcp_servers(self, class: &str, method: &str) -> Vec<(String, Resolution)> {
        let hierarchy = self.hierarchy;
        if hierarchy.access(Kind::Method, class, method) != Access::Shared {
            return Vec::new();
        }
        let is = |base: &str| return hierarchy.exists(base) && hierarchy.is(class, base);
        if is(SERVER) && listed(SERVER_HOOKS, method) {
            return vec![(class.to_owned(), Resolution::Typed)];
        }
        if is(PRIMITIVE) && listed(PRIMITIVE_HOOKS, method) {
            return listing(self, class, method);
        }
        return Vec::new();
    }
}

fn registered(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let servers = framework.mcp_servers(member.class, member.method);
    return [Resolution::Typed, Resolution::ByName]
        .into_iter()
        .filter_map(|resolution| {
            let occasions: Vec<Occasion> = servers
                .iter()
                .filter(|(_, served)| return *served == resolution)
                .flat_map(|(server, _)| {
                    return REGISTRARS.iter().map(move |(registrar, edge)| {
                        return Occasion::Passed(Passing {
                            class: (*registrar).to_owned(),
                            edge: *edge,
                            members: REGISTERS
                                .iter()
                                .map(|register| return (*register).to_owned())
                                .collect(),
                            at: At::Argument(SERVER_CLASS, Items::Value),
                            passed: server.clone(),
                        });
                    });
                })
                .collect();
            if occasions.is_empty() {
                return None;
            }
            return Some(Trigger {
                cause: Cause::Lifecycle,
                occasions,
                resolution,
            });
        })
        .collect();
}
