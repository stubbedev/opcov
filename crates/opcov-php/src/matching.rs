use std::collections::BTreeMap;

use std::collections::BTreeSet;

use mago_codex::metadata::CodebaseMetadata;
use mago_word::{ascii_lowercase_word, word};

use crate::eloquent::reaching;
use crate::facts::{
    CONSTRUCTOR, DESTRUCTOR, IMPLIED, Magic, NEW, Reference, implied_words, serves,
};
use crate::hierarchy::{Audience, Hierarchy, Scope};
use crate::laravel::testing::Tested;
use crate::laravel::{Forwards, convention_words};
use crate::narrowing::constructs;
use crate::syntax::short_name;
use crate::target::{Kind, Request, Resolution, Target, Unknown};
use crate::triggers::{Armed, Framework, Moment};
use crate::types::{Classes, Dispatch};

const VIA: &str = " via ";

pub(crate) type ChangedLines = BTreeMap<String, Vec<(u32, u32)>>;

pub(crate) struct Match {
    pub(crate) target: String,
    pub(crate) resolution: Resolution,
}

fn lower(text: &str) -> String {
    return text.to_ascii_lowercase();
}

fn prefixed(class: &str, prefix: Option<&str>) -> bool {
    let Some(prefix) = prefix else {
        return true;
    };
    return class
        .as_bytes()
        .get(..prefix.len())
        .is_some_and(|head| return head.eq_ignore_ascii_case(prefix.as_bytes()));
}

struct Declared {
    target: Target,
    class: String,
    audience: Audience,
}

pub(crate) struct Matcher<'c> {
    framework: Framework<'c>,
    hierarchy: Hierarchy<'c>,
    codebase: &'c CodebaseMetadata,
    forwards: &'c Forwards,
    members: BTreeMap<(Kind, String), Vec<Declared>>,
    globals: BTreeMap<(Kind, String), Target>,
    armed: Vec<Armed>,
    gated: BTreeSet<String>,
    gate: BTreeSet<String>,
}

impl<'c> Matcher<'c> {
    pub(crate) fn new(
        framework: Framework<'c>,
        forwards: &'c Forwards,
        request: &Request,
        changed: Option<&'c ChangedLines>,
    ) -> Self {
        let hierarchy = framework.hierarchy();
        let mut matcher = Self {
            framework,
            hierarchy,
            codebase: hierarchy.codebase(),
            forwards,
            members: BTreeMap::new(),
            globals: BTreeMap::new(),
            armed: Vec::new(),
            gated: BTreeSet::new(),
            gate: BTreeSet::new(),
        };
        for target in &request.targets {
            let lines = changed.and_then(|changed| return changed.get(&target.to_string()));
            matcher.armed.extend(
                framework
                    .target_triggers_changed(target, lines.map(Vec::as_slice))
                    .into_iter()
                    .map(|trigger| return Armed::new(target, trigger)),
            );
            let key = (target.kind, target.kind.member_key(&target.member));
            let Some(class) = &target.class else {
                matcher.globals.insert(key, target.clone());
                continue;
            };
            matcher.members.entry(key).or_default().push(Declared {
                target: target.clone(),
                class: class.clone(),
                audience: matcher
                    .hierarchy
                    .audience(target.kind, class, &target.member),
            });
        }
        let mut seeds = Vec::new();
        for armed in &matcher.armed {
            let (needles, seeded) = framework.gated(armed);
            matcher
                .gated
                .extend(needles.iter().map(|needle| return lower(needle)));
            seeds.extend(seeded);
        }
        matcher.gate = reaching(matcher.codebase, &seeds);
        return matcher;
    }

    fn declaring(&self, kind: Kind, receiver: &str, member: &str) -> Option<String> {
        return match kind {
            Kind::Method => self
                .codebase
                .get_declaring_method_class(receiver.as_bytes(), member.as_bytes())
                .map(|class| return class.to_string()),
            Kind::Property => self
                .codebase
                .get_declaring_property_class(receiver.as_bytes(), format!("${member}").as_bytes())
                .map(|class| return class.to_string()),
            Kind::Constant => self.declaring_constant(receiver, member),
            Kind::Function | Kind::GlobalConstant | Kind::View => None,
        };
    }

    fn declaring_constant(&self, receiver: &str, member: &str) -> Option<String> {
        let name = word(member.as_bytes());
        let declares = |class: &str| {
            return self
                .codebase
                .get_class_like(class.as_bytes())
                .is_some_and(|metadata| {
                    return metadata.constants.contains_key(&name)
                        || metadata.enum_cases.contains_key(&name);
                });
        };
        let metadata = self.codebase.get_class_like(receiver.as_bytes())?;
        if !declares(receiver) {
            return None;
        }
        let topmost = metadata
            .all_parent_classes
            .iter()
            .map(|parent| return parent.to_string())
            .filter(|parent| return declares(parent))
            .max_by_key(|parent| {
                return self
                    .codebase
                    .get_class_like(parent.as_bytes())
                    .map_or(0, |ancestor| return ancestor.all_parent_classes.len());
            });
        return Some(topmost.unwrap_or_else(|| return metadata.original_name.to_string()));
    }

    fn receiver_reaches(&self, kind: Kind, receiver: &str, target: &str, member: &str) -> bool {
        if self.hierarchy.is_trait(target) {
            return self.hierarchy.uses_trait(receiver, target);
        }
        if self.hierarchy.is(target, receiver) {
            return true;
        }
        if !self.hierarchy.is(receiver, target) {
            return false;
        }
        return self
            .declaring(kind, receiver, member)
            .is_some_and(|declaring| {
                return self.hierarchy.is(target, &declaring)
                    || self.hierarchy.is_trait(&declaring)
                        && self.hierarchy.uses_trait(target, &declaring);
            });
    }

    fn forwarded(&self, receivers: &Classes) -> Vec<String> {
        let mut forwarded: Vec<String> = receivers
            .known()
            .iter()
            .filter_map(|class| return self.forwards.get(&lower(class)))
            .flatten()
            .cloned()
            .collect();
        forwarded.sort();
        forwarded.dedup();
        return forwarded;
    }

    fn with_forwards(&self, receivers: &Classes) -> Classes {
        let mut classes = receivers.known().to_vec();
        classes.extend(self.forwarded(receivers));
        classes.sort();
        classes.dedup();
        return receivers.with(classes);
    }

    fn nearest_constant(&self, receiver: &str, member: &str) -> Option<String> {
        let name = word(member.as_bytes());
        let declares = |metadata: &mago_codex::metadata::class_like::ClassLikeMetadata| {
            return metadata.constants.get(&name).is_some_and(|constant| {
                return constant.span.file_id == metadata.span.file_id
                    && metadata.span.contains(&constant.span.start);
            }) || metadata.enum_cases.contains_key(&name);
        };
        let mut current = self.codebase.get_class_like(receiver.as_bytes());
        let start = current;
        while let Some(metadata) = current {
            if declares(metadata) {
                return Some(metadata.original_name.to_string());
            }
            current = metadata
                .direct_parent_class
                .and_then(|parent| return self.codebase.get_class_like(parent.as_bytes()));
        }
        let mut interfaces: Vec<String> = start
            .into_iter()
            .flat_map(|metadata| return metadata.all_parent_interfaces.iter())
            .filter_map(|interface| return self.codebase.get_class_like(interface.as_bytes()))
            .filter(|interface| return declares(interface))
            .map(|interface| return interface.original_name.to_string())
            .collect();
        interfaces.sort();
        return interfaces.into_iter().next();
    }

    fn bound(&self, kind: Kind, receiver: &str, member: &str) -> Option<String> {
        return match kind {
            Kind::Method | Kind::Property => self.declaring(kind, receiver, member),
            Kind::Constant => self.nearest_constant(receiver, member),
            Kind::Function | Kind::GlobalConstant | Kind::View => None,
        };
    }

    fn reaches(
        &self,
        dispatch: Dispatch,
        kind: Kind,
        receiver: &str,
        class: &str,
        member: &str,
    ) -> bool {
        if !self.hierarchy.exists(class) || !self.hierarchy.exists(receiver) {
            return false;
        }
        return match dispatch {
            Dispatch::Late => self.receiver_reaches(kind, receiver, class, member),
            Dispatch::Exact => self.bound(kind, receiver, member).is_some_and(|bound| {
                return bound.eq_ignore_ascii_case(class)
                    || self.hierarchy.is_trait(&bound)
                        && self
                            .trait_copy(receiver, &bound)
                            .is_some_and(|copy| return copy.eq_ignore_ascii_case(class));
            }),
        };
    }

    fn resolution(
        &self,
        dispatch: Dispatch,
        kind: Kind,
        receiver: &str,
        class: &str,
        member: &str,
    ) -> Option<Resolution> {
        if !self.reaches(dispatch, kind, receiver, class, member) {
            return None;
        }
        let undetermined = dispatch == Dispatch::Late
            && kind == Kind::Method
            && !self.hierarchy.is_trait(class)
            && !self.hierarchy.is(receiver, class)
            && self.several_bodies(receiver, member);
        return Some(if undetermined {
            Resolution::Dispatched
        } else {
            Resolution::Typed
        });
    }

    fn several_bodies(&self, receiver: &str, member: &str) -> bool {
        let codebase = self.codebase;
        let instantiable = |class: &str| {
            return codebase
                .get_class_like(class.as_bytes())
                .is_some_and(|metadata| {
                    return metadata.kind.is_enum()
                        || metadata.kind.is_class() && !metadata.flags.is_abstract();
                });
        };
        if instantiable(receiver) {
            return false;
        }
        let bodies: BTreeSet<String> = codebase
            .get_all_descendants(receiver.as_bytes())
            .iter()
            .map(ToString::to_string)
            .filter(|class| return instantiable(class))
            .filter_map(|class| {
                return codebase
                    .get_declaring_method_class(class.as_bytes(), member.as_bytes())
                    .map(|declaring| return declaring.to_string().to_ascii_lowercase());
            })
            .collect();
        return bodies.len() > 1;
    }

    fn trait_copy(&self, receiver: &str, used: &str) -> Option<String> {
        let used = ascii_lowercase_word(used.as_bytes());
        let mut current = self.codebase.get_class_like(receiver.as_bytes());
        while let Some(metadata) = current {
            if metadata.used_traits.contains(&used) {
                return Some(metadata.original_name.to_string());
            }
            current = metadata
                .direct_parent_class
                .and_then(|parent| return self.codebase.get_class_like(parent.as_bytes()));
        }
        return None;
    }

    fn member_use(
        &self,
        kind: Kind,
        member: &str,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Scope<'_>,
    ) -> Vec<Match> {
        return self
            .member_use_admitting(kind, member, receivers, dispatch, scope, |_| return true);
    }

    fn member_use_admitting(
        &self,
        kind: Kind,
        member: &str,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Scope<'_>,
        admits: impl Fn(&str) -> bool,
    ) -> Vec<Match> {
        let candidates = self
            .members
            .get(&(kind, kind.member_key(member)))
            .into_iter()
            .flatten();
        return candidates
            .filter(|declared| return self.hierarchy.sees(scope, &declared.audience))
            .filter_map(|declared| {
                let resolution = receivers.resolving(|receiver| {
                    return self.resolution(dispatch, kind, receiver, &declared.class, member);
                })?;
                if matches!(resolution, Resolution::Unresolved(_)) && !admits(&declared.class) {
                    return None;
                }
                return Some(Match {
                    target: declared.target.to_string(),
                    resolution,
                });
            })
            .collect();
    }

    fn any_use(
        &self,
        kind: Kind,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Scope<'_>,
    ) -> Vec<Match> {
        let receivers = if kind == Kind::Method {
            self.with_forwards(receivers)
        } else {
            receivers.clone()
        };
        return self
            .members
            .iter()
            .filter(|((declared_kind, _), _)| return *declared_kind == kind)
            .flat_map(|(_, declared)| return declared.iter())
            .filter(|declared| return self.hierarchy.sees(scope, &declared.audience))
            .filter_map(|declared| {
                let reached = receivers.matching(|receiver| {
                    return self.reaches(
                        dispatch,
                        kind,
                        receiver,
                        &declared.class,
                        &declared.target.member,
                    );
                })?;
                return Some(Match {
                    target: declared.target.to_string(),
                    resolution: reached.max(Resolution::Unresolved(Unknown::Name)),
                });
            })
            .collect();
    }

    fn magic_use(
        &self,
        magic: Magic,
        member: Option<&str>,
        receivers: &Classes,
        dispatch: Dispatch,
        scope: Scope<'_>,
    ) -> Vec<Match> {
        let method = magic.method();
        let candidates = self
            .members
            .get(&(Kind::Method, Kind::Method.member_key(method)))
            .into_iter()
            .flatten();
        return candidates
            .filter(|declared| return self.hierarchy.sees(scope, &declared.audience))
            .filter_map(|declared| {
                let reached = receivers.matching(|receiver| {
                    let runtime = if self.hierarchy.is(&declared.class, receiver) {
                        declared.class.as_str()
                    } else {
                        receiver
                    };
                    return self.reaches(dispatch, Kind::Method, receiver, &declared.class, method)
                        && member.is_none_or(|member| {
                            return !serves(self.hierarchy, magic, runtime, member, scope);
                        });
                })?;
                return Some(Match {
                    target: declared.target.to_string(),
                    resolution: if member.is_some() {
                        reached
                    } else {
                        reached.max(Resolution::Unresolved(Unknown::Name))
                    },
                });
            })
            .collect();
    }

    fn global_use(&self, kind: Kind, candidates: &[String]) -> Vec<Match> {
        return candidates
            .iter()
            .find_map(|candidate| return self.globals.get(&(kind, kind.member_key(candidate))))
            .map_or_else(Vec::new, |target| {
                return vec![Match {
                    target: target.to_string(),
                    resolution: Resolution::Typed,
                }];
            });
    }

    fn triggered(&self, reference: &Reference, scope: Option<&str>) -> Vec<Match> {
        if self.armed.is_empty() {
            return Vec::new();
        }
        let mut found = Vec::new();
        for occurrence in self.framework.occurrences(reference) {
            found.extend(self.armed.iter().filter_map(|armed| {
                let resolution = armed.reached(self.hierarchy, &occurrence, scope)?;
                return Some(Match {
                    target: armed.target.clone(),
                    resolution,
                });
            }));
        }
        return found;
    }

    fn member_uses(&self, reference: &Reference, scope: Scope<'_>) -> Vec<Match> {
        return match reference {
            Reference::Function { candidates, .. } => self.global_use(Kind::Function, candidates),
            Reference::Constant { candidates } => self.global_use(Kind::GlobalConstant, candidates),
            Reference::Method {
                member,
                receivers,
                dispatch,
                ..
            } => self.member_use(
                Kind::Method,
                member,
                &self.with_forwards(receivers),
                *dispatch,
                scope,
            ),
            Reference::Static {
                member,
                receivers,
                dispatch,
                ..
            } => {
                let mut found = self.member_use(Kind::Method, member, receivers, *dispatch, scope);
                found.extend(self.member_use(
                    Kind::Method,
                    member,
                    &Classes::Known(self.forwarded(receivers)),
                    Dispatch::Late,
                    scope,
                ));
                found
            }
            Reference::New {
                classes,
                dispatch,
                supply,
                prefix,
            } => [CONSTRUCTOR, DESTRUCTOR]
                .iter()
                .flat_map(|member| {
                    return self.member_use_admitting(
                        Kind::Method,
                        member,
                        classes,
                        *dispatch,
                        scope,
                        |class| {
                            return prefixed(class, prefix.as_deref())
                                && supply.as_ref().is_none_or(|supply| {
                                    return constructs(
                                        self.codebase,
                                        class,
                                        supply.arity,
                                        &supply.objects,
                                    );
                                });
                        },
                    );
                })
                .collect(),
            Reference::ClassConstant {
                member,
                classes,
                dispatch,
            } => self.member_use(Kind::Constant, member, classes, *dispatch, scope),
            Reference::Property {
                member,
                receivers,
                dispatch,
            } => self.member_use(Kind::Property, member, receivers, *dispatch, scope),
            Reference::Any {
                kind,
                receivers,
                dispatch,
            } => self.any_use(*kind, receivers, *dispatch, scope),
            Reference::Magic {
                magic,
                member,
                receivers,
                dispatch,
            } => self.magic_use(*magic, member.as_deref(), receivers, *dispatch, scope),
            Reference::Passed { .. }
            | Reference::Handed { .. }
            | Reference::Responded(_)
            | Reference::Ruled { .. }
            | Reference::Eloquent(_)
            | Reference::Tested(Tested::Requested(_)) => Vec::new(),
            Reference::Tested(Tested::Expected {
                member,
                receivers,
                facade,
            }) => {
                let receivers = if *facade {
                    Classes::Known(self.forwarded(receivers))
                } else {
                    receivers.clone()
                };
                self.member_use(Kind::Method, member, &receivers, Dispatch::Exact, scope)
            }
        };
    }

    pub(crate) fn matches(&self, reference: &Reference, scope: Scope<'_>) -> Vec<Match> {
        let mut found = self.member_uses(reference, scope);
        found.extend(self.triggered(reference, scope.class()));
        return found;
    }

    pub(crate) fn implied(&self) -> bool {
        let implied = |name: &str| {
            return IMPLIED
                .iter()
                .any(|method| return method.eq_ignore_ascii_case(name));
        };
        return self
            .members
            .keys()
            .any(|(kind, member)| return *kind == Kind::Method && implied(member))
            || self
                .armed
                .iter()
                .flat_map(|armed| return self.framework.needles(armed))
                .any(|needle| return implied(&needle));
    }

    pub(crate) fn reached_through(&self, receivers: &BTreeSet<String>) -> bool {
        if !self.armed.is_empty() {
            return true;
        }
        let forwarded = self.forwarded(&Classes::Known(receivers.iter().cloned().collect()));
        let related = |receiver: &str, class: &str| {
            return !self.hierarchy.exists(receiver)
                || self.hierarchy.is_trait(class)
                || self.hierarchy.is(receiver, class)
                || self.hierarchy.is(class, receiver);
        };
        return self.members.values().flatten().any(|declared| {
            return receivers
                .iter()
                .chain(&forwarded)
                .any(|receiver| return related(receiver, &declared.class));
        });
    }

    pub(crate) const fn names_members(&self) -> bool {
        return !self.members.is_empty();
    }

    pub(crate) fn gates(&self, references: &BTreeSet<String>) -> bool {
        return !self.gate.is_empty()
            && references
                .iter()
                .any(|reference| return self.gate.contains(&lower(reference)));
    }

    pub(crate) fn needles(&self) -> BTreeSet<String> {
        let mut needles = self.text_needles();
        needles.extend(self.gated.iter().cloned());
        needles.remove("");
        return needles;
    }

    pub(crate) fn text_needles(&self) -> BTreeSet<String> {
        let constructs = self
            .members
            .contains_key(&(Kind::Method, CONSTRUCTOR.to_owned()));
        let mut needles: BTreeSet<String> = self
            .members
            .keys()
            .chain(self.globals.keys())
            .map(|(_, member)| return short_name(member).to_owned())
            .chain(constructs.then(|| return NEW.to_owned()))
            .chain(
                self.members
                    .keys()
                    .filter(|(kind, _)| return *kind == Kind::Method)
                    .flat_map(|(_, member)| {
                        let mut words = implied_words(member);
                        words.extend(convention_words(member, Moment::Responded.words()));
                        return words;
                    })
                    .map(str::to_owned),
            )
            .chain(
                self.armed
                    .iter()
                    .flat_map(|armed| return self.framework.needles(armed)),
            )
            .map(|needle| return needle.to_ascii_lowercase())
            .collect();
        needles.remove("");
        return needles;
    }

    pub(crate) fn attributed(&self, target: String, using: Option<&str>) -> String {
        let Some(using) = using else {
            return target;
        };
        let class = target
            .split_once(' ')
            .and_then(|(_, member)| return member.split_once("::"))
            .map(|(class, _)| return class.to_owned());
        return match class {
            Some(class) if self.hierarchy.is(using, &class) => format!("{target}{VIA}{using}"),
            _ => target,
        };
    }
}
