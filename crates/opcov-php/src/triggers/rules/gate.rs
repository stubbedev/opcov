use super::{Feature, Framework, Member, listed, same};
use crate::facts::{CONSTRUCTOR as CONSTRUCTOR_NAME, Passed};
use crate::hierarchy::Hierarchy;
use crate::laravel::{
    Abilities, AbilityName, Gate, ability_method, bound_by_actions, public_method, resolved_ability,
};
use crate::target::{Resolution, Unknown};
use crate::triggers::{Cause, Edge, Occasion, Passes, Trigger, any_is};
use crate::types::Classes;

const GATE_FACADE: &str = "Illuminate\\Support\\Facades\\Gate";
const GATE_CONTRACT: &str = "Illuminate\\Contracts\\Auth\\Access\\Gate";
const AUTHORIZABLE_CONTRACT: &str = "Illuminate\\Contracts\\Auth\\Access\\Authorizable";
const AUTHORIZABLE: &str = "Illuminate\\Foundation\\Auth\\Access\\Authorizable";
const AUTHORIZES_REQUESTS: &str = "Illuminate\\Foundation\\Auth\\Access\\AuthorizesRequests";
const ROUTE: &str = "Illuminate\\Routing\\Route";
const ROUTE_REGISTRAR: &str = "Illuminate\\Routing\\RouteRegistrar";
const ROUTER: &str = "Illuminate\\Routing\\Router";
const ROUTE_FACADE: &str = "Illuminate\\Support\\Facades\\Route";
const CONTROLLER: &str = "Illuminate\\Routing\\Controller";
const AUTHORIZE: &str = "Illuminate\\Auth\\Middleware\\Authorize";
const CAN_ALIAS: &str = "can";
const BEFORE: &str = "before";
const CLASS_SEPARATOR: char = '\\';
const QUOTE: char = '"';
const APOSTROPHE: char = '\'';

const GATE_CHECKS: &[&str] = &[
    "allows",
    "denies",
    "check",
    "any",
    "none",
    "authorize",
    "inspect",
    "raw",
];
const USER_CHECKS: &[&str] = &["can", "canAny", "cant", "cannot"];
const CONTRACT_CHECKS: &[&str] = &["can"];
const AUTHORIZE_CHECKS: &[&str] = &["authorize"];
const AUTHORIZE_FOR_USER: &[&str] = &["authorizeForUser"];
const AUTHORIZE_RESOURCE: &[&str] = &["authorizeResource"];
const ROUTE_CAN: &[&str] = &["can"];
const MIDDLEWARE: &[&str] = &["middleware"];
const CONTROLLER_MIDDLEWARE: &str = "Illuminate\\Routing\\Controllers\\Middleware";
const HAS_MIDDLEWARE: &str = "Illuminate\\Routing\\Controllers\\HasMiddleware";
const CONSTRUCTOR: &[&str] = &[CONSTRUCTOR_NAME];
const UNAMBIGUOUS: &[&str] = &[
    "allows",
    "denies",
    "authorize",
    "authorizeForUser",
    "authorizeResource",
    "canAny",
    "cannot",
    "cant",
];

pub(super) static PASSED: &[&[&str]] = &[
    GATE_CHECKS,
    USER_CHECKS,
    AUTHORIZE_CHECKS,
    AUTHORIZE_FOR_USER,
    AUTHORIZE_RESOURCE,
    ROUTE_CAN,
    MIDDLEWARE,
    CONSTRUCTOR,
];

pub(super) static RETURNED: &[&str] = MIDDLEWARE;

pub(super) static FEATURE: Feature = Feature {
    rules: &[abilities],
    creators: &[],
    callers: &[],
};

#[derive(Debug, Clone, Copy)]
enum Form {
    Direct { ability: usize, subject: usize },
    Guessed { ability: usize, subject: usize },
    Resource,
    RouteCan,
    Middleware(Bound),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Bound {
    Route,
    Controller,
}

struct Check {
    class: &'static str,
    edge: Edge,
    members: &'static [&'static str],
    form: Form,
}

const DIRECT: Form = Form::Direct {
    ability: 0,
    subject: 1,
};

const CHECKS: [Check; 17] = [
    Check {
        class: GATE_FACADE,
        edge: Edge::Class,
        members: GATE_CHECKS,
        form: DIRECT,
    },
    Check {
        class: GATE_CONTRACT,
        edge: Edge::Object,
        members: GATE_CHECKS,
        form: DIRECT,
    },
    Check {
        class: AUTHORIZABLE_CONTRACT,
        edge: Edge::Object,
        members: CONTRACT_CHECKS,
        form: DIRECT,
    },
    Check {
        class: AUTHORIZABLE,
        edge: Edge::Object,
        members: USER_CHECKS,
        form: DIRECT,
    },
    Check {
        class: AUTHORIZES_REQUESTS,
        edge: Edge::Object,
        members: AUTHORIZE_CHECKS,
        form: Form::Guessed {
            ability: 0,
            subject: 1,
        },
    },
    Check {
        class: AUTHORIZES_REQUESTS,
        edge: Edge::Object,
        members: AUTHORIZE_FOR_USER,
        form: Form::Guessed {
            ability: 1,
            subject: 2,
        },
    },
    Check {
        class: AUTHORIZES_REQUESTS,
        edge: Edge::Object,
        members: AUTHORIZE_RESOURCE,
        form: Form::Resource,
    },
    Check {
        class: ROUTE,
        edge: Edge::Object,
        members: ROUTE_CAN,
        form: Form::RouteCan,
    },
    Check {
        class: ROUTE_REGISTRAR,
        edge: Edge::Object,
        members: ROUTE_CAN,
        form: Form::RouteCan,
    },
    Check {
        class: ROUTE_FACADE,
        edge: Edge::Class,
        members: ROUTE_CAN,
        form: Form::RouteCan,
    },
    Check {
        class: ROUTE,
        edge: Edge::Object,
        members: MIDDLEWARE,
        form: Form::Middleware(Bound::Route),
    },
    Check {
        class: ROUTE_REGISTRAR,
        edge: Edge::Object,
        members: MIDDLEWARE,
        form: Form::Middleware(Bound::Route),
    },
    Check {
        class: ROUTE_FACADE,
        edge: Edge::Class,
        members: MIDDLEWARE,
        form: Form::Middleware(Bound::Route),
    },
    Check {
        class: ROUTER,
        edge: Edge::Object,
        members: MIDDLEWARE,
        form: Form::Middleware(Bound::Route),
    },
    Check {
        class: CONTROLLER,
        edge: Edge::Object,
        members: MIDDLEWARE,
        form: Form::Middleware(Bound::Controller),
    },
    Check {
        class: HAS_MIDDLEWARE,
        edge: Edge::Class,
        members: MIDDLEWARE,
        form: Form::Middleware(Bound::Controller),
    },
    Check {
        class: CONTROLLER_MIDDLEWARE,
        edge: Edge::Class,
        members: CONSTRUCTOR,
        form: Form::Middleware(Bound::Controller),
    },
];

#[derive(Debug, Clone, PartialEq, Eq)]
enum Reach {
    Policy { class: String, method: String },
    Before { class: String },
    Defined { abilities: Vec<AbilityName> },
    Every,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct AbilityCheck {
    gate: Gate,
    reach: Reach,
}

struct Asked {
    abilities: Abilities,
    subjects: Classes,
}

fn union(left: &Classes, right: &Classes) -> Classes {
    let mut classes: Vec<String> = left.known().iter().chain(right.known()).cloned().collect();
    classes.sort();
    classes.dedup();
    if left.is_open() || right.is_open() {
        return Classes::Open(classes);
    }
    return Classes::Known(classes);
}

fn subject_of(arguments: &[Passed], position: usize) -> Classes {
    return arguments
        .get(position)
        .map_or(Classes::Known(Vec::new()), |argument| {
            return union(&argument.classes, &argument.first);
        });
}

fn models(names: &[String], controller: Option<(Hierarchy<'_>, &str)>) -> Classes {
    let Some(first) = names.first() else {
        return Classes::Known(Vec::new());
    };
    let first = first.trim();
    if first.contains(CLASS_SEPARATOR) {
        return Classes::Known(vec![first.trim_start_matches(CLASS_SEPARATOR).to_owned()]);
    }
    let quoted = [QUOTE, APOSTROPHE].iter().any(|quote| {
        return first.len() > 1 && first.starts_with(*quote) && first.ends_with(*quote);
    });
    if quoted {
        return Classes::Known(Vec::new());
    }
    let bound = controller.map_or_else(Vec::new, |(hierarchy, controller)| {
        return bound_by_actions(hierarchy, controller, first);
    });
    if bound.is_empty() {
        return Classes::unknown();
    }
    return Classes::Known(bound);
}

fn middleware_check(middleware: &str, controller: Option<(Hierarchy<'_>, &str)>) -> Option<Asked> {
    let (name, parameters) = middleware.split_once(':')?;
    let name = name.trim_start_matches(CLASS_SEPARATOR);
    if !same(name, CAN_ALIAS) && !same(name, AUTHORIZE) {
        return None;
    }
    let mut parameters = parameters.split(',').map(str::to_owned);
    let ability = parameters.next()?;
    let named: Vec<String> = parameters.collect();
    return Some(Asked {
        abilities: Abilities::of(vec![ability]),
        subjects: models(&named, controller),
    });
}

impl AbilityCheck {
    pub(crate) fn needles() -> Vec<String> {
        return CHECKS
            .iter()
            .flat_map(|check| return check.members.iter())
            .map(|member| return (*member).to_owned())
            .collect();
    }

    fn guessed(
        &self,
        hierarchy: Hierarchy<'_>,
        argument: &Passed,
        within: Option<&str>,
        scope: Option<&str>,
    ) -> Option<Abilities> {
        let objects = argument
            .classes
            .known()
            .iter()
            .any(|class| return hierarchy.exists(class))
            || argument
                .strings
                .iter()
                .any(|name| return name.contains(CLASS_SEPARATOR));
        if !objects {
            return (argument.classes.is_open() && argument.strings.is_empty())
                .then(Abilities::unknown);
        }
        let method = within?;
        let map = scope.and_then(|controller| {
            return self.gate.resource_abilities(hierarchy, controller);
        });
        let Some(map) = map else {
            return Some(Abilities::unknown());
        };
        let ability = map
            .into_iter()
            .find(|(guessed, _)| return guessed == method)
            .map_or_else(|| return method.to_owned(), |(_, ability)| return ability);
        return Some(Abilities::of(vec![ability]));
    }

    fn asked(
        &self,
        hierarchy: Hierarchy<'_>,
        form: Form,
        arguments: &[Passed],
        within: Option<&str>,
        scope: Option<&str>,
    ) -> Vec<Asked> {
        return match form {
            Form::Direct { ability, subject } => arguments
                .get(ability)
                .map(|argument| {
                    return Asked {
                        abilities: Abilities::of(argument.strings.clone()),
                        subjects: subject_of(arguments, subject),
                    };
                })
                .into_iter()
                .collect(),
            Form::Guessed { ability, subject } => {
                let Some(argument) = arguments.get(ability) else {
                    return Vec::new();
                };
                let named: Vec<String> = argument
                    .strings
                    .iter()
                    .filter(|name| return !name.contains(CLASS_SEPARATOR))
                    .cloned()
                    .collect();
                let mut asked = Vec::new();
                if !named.is_empty() {
                    asked.push(Asked {
                        abilities: Abilities::of(named),
                        subjects: subject_of(arguments, subject),
                    });
                }
                if let Some(abilities) = self.guessed(hierarchy, argument, within, scope) {
                    asked.push(Asked {
                        abilities,
                        subjects: union(&argument.classes, &argument.first),
                    });
                }
                asked
            }
            Form::Resource => {
                let abilities = scope
                    .and_then(|controller| {
                        return self.gate.resource_abilities(hierarchy, controller);
                    })
                    .map_or_else(Abilities::unknown, |map| {
                        return Abilities::of(
                            map.into_iter().map(|(_, ability)| return ability).collect(),
                        );
                    });
                vec![Asked {
                    abilities,
                    subjects: subject_of(arguments, 0),
                }]
            }
            Form::RouteCan => arguments
                .first()
                .map(|argument| {
                    let subjects = match arguments.get(1) {
                        None => Classes::Known(Vec::new()),
                        Some(passed) if passed.strings.is_empty() => Classes::unknown(),
                        Some(passed) => models(&passed.strings, None),
                    };
                    return Asked {
                        abilities: Abilities::of(argument.strings.clone()),
                        subjects,
                    };
                })
                .into_iter()
                .collect(),
            Form::Middleware(bound) => {
                let controller = match bound {
                    Bound::Route => None,
                    Bound::Controller => scope.map(|controller| return (hierarchy, controller)),
                };
                arguments
                    .first()
                    .into_iter()
                    .flat_map(|argument| return argument.strings.iter())
                    .filter_map(|middleware| return middleware_check(middleware, controller))
                    .collect()
            }
        };
    }

    fn subjects_reach(
        hierarchy: Hierarchy<'_>,
        subjects: &Classes,
        each: impl Fn(&str) -> Option<Resolution>,
    ) -> Option<Resolution> {
        return subjects
            .known()
            .iter()
            .filter(|subject| return hierarchy.exists(subject))
            .filter_map(|subject| return each(subject))
            .min()
            .or_else(|| {
                return subjects
                    .is_open()
                    .then_some(Resolution::Unresolved(Unknown::Receiver));
            });
    }

    fn named_method(abilities: &Abilities, matches: impl Fn(&str) -> bool) -> Option<Resolution> {
        if abilities
            .names
            .iter()
            .any(|ability| return matches(&ability_method(ability)))
        {
            return Some(Resolution::Typed);
        }
        return abilities
            .open
            .then_some(Resolution::Unresolved(Unknown::Name));
    }

    fn defined(
        &self,
        hierarchy: Hierarchy<'_>,
        asked: &Asked,
        registered: &AbilityName,
    ) -> Option<Resolution> {
        let Some(name) = resolved_ability(hierarchy, registered) else {
            return Some(Resolution::ByName);
        };
        let ability = if asked.abilities.names.contains(&name) {
            Resolution::Typed
        } else if asked.abilities.open {
            Resolution::Unresolved(Unknown::Name)
        } else {
            return None;
        };
        if asked.subjects.known().is_empty() && !asked.subjects.is_open() {
            return Some(ability);
        }
        let unshadowed = Self::subjects_reach(hierarchy, &asked.subjects, |subject| {
            return match self.gate.takes_over(hierarchy, subject, &name) {
                Some(Resolution::Typed) => None,
                Some(Resolution::Dispatched | Resolution::ByName | Resolution::Unresolved(_)) => {
                    Some(Resolution::ByName)
                }
                None => Some(Resolution::Typed),
            };
        })?;
        return Some(ability.max(unshadowed));
    }

    fn reach(&self, hierarchy: Hierarchy<'_>, asked: &Asked, weak: bool) -> Option<Resolution> {
        if weak && asked.abilities.open {
            return None;
        }
        return match &self.reach {
            Reach::Policy { class, method } => {
                let ability =
                    Self::named_method(&asked.abilities, |wanted| return same(wanted, method))?;
                let subject = Self::subjects_reach(hierarchy, &asked.subjects, |subject| {
                    return self.gate.policy_reaches(hierarchy, subject, class);
                })?;
                Some(ability.max(subject))
            }
            Reach::Before { class } => {
                let through_policy = Self::named_method(&asked.abilities, |wanted| {
                    return public_method(hierarchy, class, wanted);
                })
                .and_then(|ability| {
                    return Self::subjects_reach(hierarchy, &asked.subjects, |subject| {
                        return self.gate.policy_reaches(hierarchy, subject, class);
                    })
                    .map(|subject| return subject.max(ability));
                });
                let through_definition = self
                    .gate
                    .abilities_through_policy(class)
                    .iter()
                    .filter_map(|registered| return self.defined(hierarchy, asked, registered))
                    .min();
                through_policy.into_iter().chain(through_definition).min()
            }
            Reach::Defined { abilities } => abilities
                .iter()
                .filter_map(|registered| return self.defined(hierarchy, asked, registered))
                .min(),
            Reach::Every => (!weak
                || asked
                    .abilities
                    .names
                    .iter()
                    .any(|ability| return self.gate.defines(hierarchy, ability)))
            .then_some(Resolution::Typed),
        };
    }

    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        passes: &Passes<'_>,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        return CHECKS
            .iter()
            .filter(|check| return check.edge.opens(Some(passes.calling)))
            .filter(|check| return listed(check.members, passes.member))
            .filter_map(|check| {
                let called = any_is(hierarchy, passes.receivers, check.class)?;
                let weak = called.unknown().is_some() && !listed(UNAMBIGUOUS, passes.member);
                return self
                    .asked(
                        hierarchy,
                        check.form,
                        passes.arguments,
                        passes.within,
                        scope,
                    )
                    .iter()
                    .filter_map(|asked| return self.reach(hierarchy, asked, weak))
                    .min()
                    .map(|reached| return reached.max(called));
            })
            .min();
    }
}

fn abilities(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    let gate = framework.hooks.gate();
    if !public_method(hierarchy, member.class, member.method) {
        return Vec::new();
    }
    let mut reaches = Vec::new();
    let policy = gate.may_be_policy(hierarchy, member.class);
    if same(member.method, BEFORE) {
        if policy || !gate.abilities_through_policy(member.class).is_empty() {
            reaches.push(Reach::Before {
                class: member.class.to_owned(),
            });
        }
    } else if policy {
        reaches.push(Reach::Policy {
            class: member.class.to_owned(),
            method: member.method.to_owned(),
        });
    }
    let defined = gate.abilities_calling(hierarchy, member.class, member.method);
    if !defined.is_empty() {
        reaches.push(Reach::Defined { abilities: defined });
    }
    if gate.intercepts(hierarchy, member.class, member.method) {
        reaches.push(Reach::Every);
    }
    if reaches.is_empty() {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Ability,
        occasions: reaches
            .into_iter()
            .map(|reach| {
                return Occasion::Ability(AbilityCheck {
                    gate: gate.clone(),
                    reach,
                });
            })
            .collect(),
        resolution: Resolution::Typed,
    }];
}
