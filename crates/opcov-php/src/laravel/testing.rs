use std::collections::BTreeMap;

use mago_span::Span;

use super::values::ALTERNATIVES;
use crate::facts::{Reference, Resolver};
use crate::hierarchy::Hierarchy;
use crate::routes::{Declared, Precedence, Route, RouteTable};
use crate::sites::{ClassReference, FirstArgument, Receiver};
use crate::target::Resolution;
use crate::triggers::any_is;
use crate::types::Classes;

mod path;
mod pest;
mod probe;

use path::{Piece, admits, literal, normalized};
pub(crate) use pest::{PestBindings, collect as collect_pest, declared_by_pest, test_case};
pub(crate) use probe::probes;

const MAKES_HTTP_REQUESTS: &str = "Illuminate\\Foundation\\Testing\\Concerns\\MakesHttpRequests";
const FACADE: &str = "Illuminate\\Support\\Facades\\Facade";
const INVOKE: &str = "__invoke";
const CALLBACK: char = '@';
const NAMESPACE: char = '\\';
const DEMETER: &str = "->";
const ALIAS: &str = "alias:";
const OVERLOAD: &str = "overload:";

const GET: &str = "GET";
const POST: &str = "POST";
const PUT: &str = "PUT";
const PATCH: &str = "PATCH";
const DELETE: &str = "DELETE";
const OPTIONS: &str = "OPTIONS";
const HEAD: &str = "HEAD";
const QUERY: &str = "QUERY";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Verb {
    Fixed(&'static str),
    Argument,
}

const REQUESTS: [(&str, Verb); 17] = [
    ("get", Verb::Fixed(GET)),
    ("getjson", Verb::Fixed(GET)),
    ("post", Verb::Fixed(POST)),
    ("postjson", Verb::Fixed(POST)),
    ("put", Verb::Fixed(PUT)),
    ("putjson", Verb::Fixed(PUT)),
    ("patch", Verb::Fixed(PATCH)),
    ("patchjson", Verb::Fixed(PATCH)),
    ("delete", Verb::Fixed(DELETE)),
    ("deletejson", Verb::Fixed(DELETE)),
    ("options", Verb::Fixed(OPTIONS)),
    ("optionsjson", Verb::Fixed(OPTIONS)),
    ("head", Verb::Fixed(HEAD)),
    ("query", Verb::Fixed(QUERY)),
    ("queryjson", Verb::Fixed(QUERY)),
    ("json", Verb::Argument),
    ("call", Verb::Argument),
];

pub(crate) fn request_members() -> impl Iterator<Item = &'static str> {
    return REQUESTS.iter().map(|(member, _)| return *member);
}

fn verb_of(member: &str) -> Option<Verb> {
    return REQUESTS
        .iter()
        .find(|(name, _)| return name.eq_ignore_ascii_case(member))
        .map(|(_, verb)| return *verb);
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Uri {
    Literal(String),
    Text(Span),
    Route(FirstArgument),
    Action(Called),
    Pieces(Vec<Self>),
    Alternatives(Vec<Self>),
    Property(String, Span),
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Called {
    Pair { class: String, method: String },
    Text(FirstArgument),
}

#[derive(Debug, Clone)]
pub(crate) enum Mocked {
    Facade(ClassReference),
    Classes(Vec<FirstArgument>),
    Property(String),
}

#[derive(Debug, Clone)]
pub(crate) enum Named {
    Spelled(FirstArgument),
    Literal(String),
}

#[derive(Debug, Clone)]
pub(crate) enum Sender {
    Object(Receiver),
    Pest { function: String, case: String },
}

#[derive(Debug, Clone)]
pub(crate) enum Probe {
    Request {
        sender: Sender,
        member: String,
        verb: Option<FirstArgument>,
        uri: Uri,
    },
    Expected {
        mocked: Mocked,
        names: Vec<Named>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
enum Destination {
    Name(String),
    Action { class: String, method: String },
    Path(Vec<Piece>),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Requested {
    member: String,
    receivers: Classes,
    verbs: Option<Vec<String>>,
    destinations: Vec<(Destination, Resolution)>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Tested {
    Requested(Requested),
    Expected {
        member: String,
        receivers: Classes,
        facade: bool,
    },
}

impl Tested {
    pub(crate) fn lookup_name(&self) -> String {
        return match self {
            Self::Requested(requested) => requested.member.to_ascii_lowercase(),
            Self::Expected { member, .. } => member.to_ascii_lowercase(),
        };
    }

    pub(crate) fn for_copy(&self, user: &str, parent: Option<&str>) -> Self {
        return match self {
            Self::Requested(requested) => Self::Requested(Requested {
                receivers: requested.receivers.for_copy(user, parent),
                ..requested.clone()
            }),
            Self::Expected {
                member,
                receivers,
                facade,
            } => Self::Expected {
                member: member.clone(),
                receivers: receivers.for_copy(user, parent),
                facade: *facade,
            },
        };
    }
}

fn pieces_of(text: &str) -> Vec<Piece> {
    return vec![Piece::Text(text.to_owned())];
}

fn called_action(text: &str) -> Destination {
    let (class, method) = text.split_once(CALLBACK).unwrap_or((text, INVOKE));
    return Destination::Action {
        class: class.trim_start_matches(NAMESPACE).to_owned(),
        method: method.to_owned(),
    };
}

fn mocked_classes(spelled: &str) -> Vec<String> {
    let mut classes = Vec::new();
    for listed in spelled.split('|') {
        if listed == "null" {
            continue;
        }
        if listed.contains(',') && !listed.contains(']') {
            classes.extend(
                listed
                    .split(',')
                    .map(|class| return class.trim().trim_start_matches(NAMESPACE).to_owned()),
            );
            continue;
        }
        let class = listed
            .strip_prefix(ALIAS)
            .or_else(|| return listed.strip_prefix(OVERLOAD))
            .unwrap_or(listed);
        let class = class
            .split_once('[')
            .map_or(class, |(class, _)| return class);
        classes.push(class.trim().trim_start_matches(NAMESPACE).to_owned());
    }
    classes.retain(|class| return !class.is_empty());
    return classes;
}

impl Resolver<'_> {
    fn spelled(&self, argument: &FirstArgument) -> Vec<String> {
        return self.names(Some(argument));
    }

    fn uri_destinations(&self, uri: &Uri) -> Vec<(Destination, Resolution)> {
        return match uri {
            Uri::Literal(text) => vec![(Destination::Path(pieces_of(text)), Resolution::Typed)],
            Uri::Text(span) | Uri::Property(_, span) => {
                let texts = self
                    .type_of(span)
                    .map_or_else(Vec::new, crate::types::literal_strings);
                if texts.is_empty() {
                    return vec![(Destination::Unknown, Resolution::ByName)];
                }
                texts
                    .iter()
                    .map(|text| return (Destination::Path(pieces_of(text)), Resolution::Typed))
                    .collect()
            }
            Uri::Route(argument) => {
                let names = self.spelled(argument);
                if names.is_empty() {
                    return vec![(Destination::Unknown, Resolution::ByName)];
                }
                names
                    .into_iter()
                    .map(|name| return (Destination::Name(name), Resolution::Typed))
                    .collect()
            }
            Uri::Action(Called::Pair { class, method }) => vec![(
                Destination::Action {
                    class: class.trim_start_matches(NAMESPACE).to_owned(),
                    method: method.clone(),
                },
                Resolution::Typed,
            )],
            Uri::Action(Called::Text(argument)) => {
                let texts = self.spelled(argument);
                if texts.is_empty() {
                    return vec![(Destination::Unknown, Resolution::ByName)];
                }
                texts
                    .iter()
                    .map(|text| return (called_action(text), Resolution::Typed))
                    .collect()
            }
            Uri::Alternatives(alternatives) => {
                let several = alternatives.len() > 1;
                alternatives
                    .iter()
                    .flat_map(|alternative| return self.uri_destinations(alternative))
                    .map(|(destination, resolution)| {
                        let resolution = if several {
                            Resolution::ByName
                        } else {
                            resolution
                        };
                        return (destination, resolution);
                    })
                    .collect()
            }
            Uri::Pieces(parts) => self.joined(parts),
        };
    }

    fn joined(&self, parts: &[Uri]) -> Vec<(Destination, Resolution)> {
        if let Some((first @ (Uri::Route(_) | Uri::Action(_)), rest)) = parts.split_first() {
            let query = rest.first().is_none_or(|next| {
                return matches!(next, Uri::Literal(text) if text.starts_with(['?', '#']));
            });
            if !query {
                return vec![(Destination::Unknown, Resolution::ByName)];
            }
            return self.uri_destinations(first);
        }
        let mut paths: Vec<(Vec<Piece>, Resolution)> = vec![(Vec::new(), Resolution::Typed)];
        for part in parts {
            let options: Vec<(Vec<Piece>, Resolution)> = match part {
                Uri::Literal(text) => vec![(pieces_of(text), Resolution::Typed)],
                other => self
                    .uri_destinations(other)
                    .into_iter()
                    .map(|(destination, resolution)| {
                        return match destination {
                            Destination::Path(pieces) => (pieces, resolution),
                            Destination::Name(_)
                            | Destination::Action { .. }
                            | Destination::Unknown => (vec![Piece::Hole], Resolution::Typed),
                        };
                    })
                    .collect(),
            };
            let mut extended = Vec::new();
            for (path, resolution) in &paths {
                for (option, chosen) in &options {
                    let mut joined = path.clone();
                    joined.extend(option.iter().cloned());
                    extended.push((joined, (*resolution).max(*chosen)));
                }
            }
            if extended.len() > ALTERNATIVES {
                return vec![(Destination::Unknown, Resolution::ByName)];
            }
            paths = extended;
        }
        return paths
            .into_iter()
            .map(|(pieces, resolution)| return (Destination::Path(pieces), resolution))
            .collect();
    }

    fn mocked(&self, mocked: &Mocked) -> Option<(Classes, bool)> {
        return match mocked {
            Mocked::Facade(reference) => {
                let facades: Vec<String> = self
                    .classes(reference)
                    .known()
                    .iter()
                    .filter(|class| {
                        return self.hierarchy.exists(class) && self.hierarchy.is(class, FACADE);
                    })
                    .cloned()
                    .collect();
                (!facades.is_empty()).then_some((Classes::Known(facades), true))
            }
            Mocked::Classes(arguments) => {
                let mut classes: Vec<String> = arguments
                    .iter()
                    .flat_map(|argument| return self.spelled(argument))
                    .flat_map(|spelled| return mocked_classes(&spelled))
                    .collect();
                classes.sort();
                classes.dedup();
                (!classes.is_empty()).then_some((Classes::Known(classes), false))
            }
            Mocked::Property(_) => None,
        };
    }

    fn sent_by(&self, sender: &Sender) -> Classes {
        return match sender {
            Sender::Object(receiver) => self.objects(receiver),
            Sender::Pest { function, case } => {
                if pest::from_plugin(function)
                    || declared_by_pest(self.hierarchy.codebase(), function)
                {
                    Classes::Known(vec![case.clone()])
                } else {
                    Classes::unknown()
                }
            }
        };
    }

    pub(crate) fn tested(&self, probe: &Probe) -> Vec<Reference> {
        return match probe {
            Probe::Request {
                sender,
                member,
                verb,
                uri,
            } => {
                let verbs = match (verb_of(member), verb) {
                    (Some(Verb::Fixed(fixed)), _) => Some(vec![fixed.to_owned()]),
                    (Some(Verb::Argument), Some(argument)) => {
                        let spelled: Vec<String> = self
                            .spelled(argument)
                            .iter()
                            .map(|verb| return verb.to_ascii_uppercase())
                            .collect();
                        (!spelled.is_empty()).then_some(spelled)
                    }
                    (Some(Verb::Argument) | None, _) => None,
                };
                let mut destinations: Vec<(Destination, Resolution)> = self
                    .uri_destinations(uri)
                    .into_iter()
                    .map(|(destination, resolution)| {
                        let Destination::Path(pieces) = destination else {
                            return (destination, resolution);
                        };
                        let pieces = normalized(pieces);
                        if pieces == [Piece::Hole] {
                            return (Destination::Unknown, Resolution::ByName);
                        }
                        return (Destination::Path(pieces), resolution);
                    })
                    .collect();
                destinations.sort();
                destinations.dedup();
                vec![Reference::Tested(Tested::Requested(Requested {
                    member: member.clone(),
                    receivers: self.sent_by(sender),
                    verbs,
                    destinations,
                }))]
            }
            Probe::Expected { mocked, names } => {
                let Some((receivers, facade)) = self.mocked(mocked) else {
                    return Vec::new();
                };
                let mut members: Vec<String> = names
                    .iter()
                    .flat_map(|named| {
                        return match named {
                            Named::Spelled(argument) => self.spelled(argument),
                            Named::Literal(literal) => vec![literal.clone()],
                        };
                    })
                    .filter_map(|name| {
                        let first = name.split(DEMETER).next().unwrap_or_default().trim();
                        return (!first.is_empty()).then(|| return first.to_owned());
                    })
                    .collect();
                members.sort();
                members.dedup();
                members
                    .into_iter()
                    .map(|member| {
                        return Reference::Tested(Tested::Expected {
                            member,
                            receivers: receivers.clone(),
                            facade,
                        });
                    })
                    .collect()
            }
        };
    }
}

fn answers(declared: &Declared, verbs: Option<&[String]>) -> bool {
    return verbs.is_none_or(|verbs| {
        return verbs.iter().any(|verb| {
            return declared
                .route
                .methods
                .iter()
                .any(|method| return method.eq_ignore_ascii_case(verb));
        });
    });
}

fn keep(selected: &mut BTreeMap<Route, Resolution>, route: &Route, resolution: Resolution) {
    selected
        .entry(route.clone())
        .and_modify(|kept| *kept = (*kept).min(resolution))
        .or_insert(resolution);
}

fn chosen<'d>(candidates: &[&'d Declared], pieces: &[Piece]) -> Vec<(&'d Declared, bool)> {
    if let [only] = candidates {
        return vec![(*only, true)];
    }
    let undecided = || {
        return candidates
            .iter()
            .map(|declared| return (*declared, false))
            .collect();
    };
    if !literal(pieces) {
        return undecided();
    }
    let mut slots: BTreeMap<(Option<&str>, &str), (usize, Precedence, &'d Declared)> =
        BTreeMap::new();
    let mut group = None;
    for declared in candidates {
        let Some(precedence) = declared.precedence else {
            return undecided();
        };
        if *group.get_or_insert(precedence.group) != precedence.group {
            return undecided();
        }
        let key = (
            declared.route.domain.as_deref(),
            declared.route.uri.as_str(),
        );
        let slot = slots
            .entry(key)
            .or_insert((precedence.position, precedence, declared));
        slot.0 = slot.0.min(precedence.position);
        if precedence.position >= slot.1.position {
            slot.1 = precedence;
            slot.2 = declared;
        }
    }
    return slots
        .into_values()
        .min_by_key(|(slot, _, _)| return *slot)
        .map_or_else(undecided, |(_, _, declared)| return vec![(declared, true)]);
}

impl Requested {
    pub(crate) fn sent(&self, hierarchy: Hierarchy<'_>) -> Option<Resolution> {
        return any_is(hierarchy, &self.receivers, MAKES_HTTP_REQUESTS);
    }

    pub(crate) fn selected(&self, routes: &RouteTable) -> BTreeMap<Route, Resolution> {
        let verbs = self.verbs.as_deref();
        let mut selected = BTreeMap::new();
        for (destination, certainty) in &self.destinations {
            match destination {
                Destination::Name(name) => {
                    for declared in routes
                        .named(name)
                        .filter(|declared| return answers(declared, verbs))
                    {
                        keep(&mut selected, &declared.route, *certainty);
                    }
                }
                Destination::Action { class, method } => {
                    for declared in routes.declared().iter().filter(|declared| {
                        return answers(declared, verbs)
                            && declared.action.as_ref().is_some_and(|action| {
                                return action.class.eq_ignore_ascii_case(class)
                                    && action.method.eq_ignore_ascii_case(method);
                            });
                    }) {
                        keep(&mut selected, &declared.route, *certainty);
                    }
                }
                Destination::Path(pieces) => {
                    let candidates: Vec<&Declared> = routes
                        .declared()
                        .iter()
                        .filter(|declared| {
                            return !declared.route.uri.is_empty()
                                && answers(declared, verbs)
                                && admits(&declared.route.uri, pieces);
                        })
                        .collect();
                    for (declared, chosen) in chosen(&candidates, pieces) {
                        let resolution = if chosen && declared.route.domain.is_none() {
                            *certainty
                        } else {
                            Resolution::ByName
                        };
                        keep(&mut selected, &declared.route, resolution);
                    }
                }
                Destination::Unknown => {
                    for declared in routes
                        .declared()
                        .iter()
                        .filter(|declared| return answers(declared, verbs))
                    {
                        keep(&mut selected, &declared.route, Resolution::ByName);
                    }
                }
            }
        }
        return selected;
    }
}
