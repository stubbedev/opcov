use mago_codex::metadata::CodebaseMetadata;

use crate::eloquent::{
    EXECUTING, INSTANTIATED, Implied, Key, MODEL, Path, RELATION_DEFINITIONS, RETRIEVING,
    Relationship, SERIALIZED, UNKNOWN_NAME, Use, folded, related, relations_of, relationship,
    snake,
};
use crate::hierarchy::Hierarchy;
use crate::sites::Calling;
use crate::target::{Resolution, Unknown};
use crate::triggers::{Occurrence, any_is};
use crate::types::Classes;

const SERIALIZING: [&str; 4] = ["toArray", "toJson", "jsonSerialize", "json_encode"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Reach {
    Retrieves,
    Executes,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum AttributeName {
    Studly(String),
    Exact(String),
}

impl AttributeName {
    fn names(&self, key: &Key) -> Option<Resolution> {
        let Key::Named(key) = key else {
            return Some(Resolution::Unresolved(Unknown::Name));
        };
        let named = match self {
            Self::Studly(studly) => folded(key) == folded(studly),
            Self::Exact(exact) => key == exact,
        };
        return named.then_some(Resolution::Typed);
    }

    fn needles(&self) -> Vec<String> {
        return match self {
            Self::Studly(studly) => vec![folded(studly), snake(studly)],
            Self::Exact(exact) => vec![exact.to_ascii_lowercase(), folded(exact)],
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Instantiation {
    Always,
    WithTrait(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum ModelUse {
    Attribute {
        owner: String,
        method: Option<String>,
        name: AttributeName,
        uses: Use,
        serialized: Option<Resolution>,
    },
    Relation {
        owner: String,
        name: String,
        sure: Resolution,
    },
    Queried {
        model: String,
        reach: Reach,
        relations: Vec<String>,
    },
    Instantiated {
        owner: String,
        method: String,
        instantiation: Instantiation,
        relations: Vec<String>,
    },
    Serialized {
        owner: String,
        method: Option<String>,
        sure: Resolution,
    },
}

pub(super) fn declares(
    hierarchy: Hierarchy<'_>,
    candidate: &str,
    owner: &str,
    method: Option<&str>,
) -> bool {
    if !hierarchy.exists(candidate) || !hierarchy.exists(owner) {
        return false;
    }
    if hierarchy.is_trait(owner) {
        return hierarchy.uses_trait(candidate, owner);
    }
    if !hierarchy.is(candidate, owner) {
        return false;
    }
    return method.is_none_or(|method| {
        return hierarchy
            .codebase()
            .get_declaring_method_class(candidate.as_bytes(), method.as_bytes())
            .is_some_and(|declaring| {
                return declaring.as_bytes().eq_ignore_ascii_case(owner.as_bytes())
                    || hierarchy.is_trait(&declaring.to_string());
            });
    });
}

fn owned(
    hierarchy: Hierarchy<'_>,
    models: &Classes,
    owner: &str,
    method: Option<&str>,
) -> Option<Resolution> {
    return models.matching(|candidate| return declares(hierarchy, candidate, owner, method));
}

fn related_classes(codebase: &CodebaseMetadata, models: &Classes, relation: &str) -> Classes {
    let mut found: Vec<String> = Vec::new();
    let mut open = models.is_open();
    for model in models.known() {
        let relationships = if relation.is_empty() {
            relations_of(codebase, model)
                .into_iter()
                .map(|function| return relationship(codebase, function))
                .collect()
        } else {
            vec![related(codebase, model, relation)]
        };
        for found_relationship in relationships {
            match found_relationship {
                Relationship::Typed(related) if related.is_empty() => open = true,
                Relationship::Typed(related) => found.extend(related),
                Relationship::Possible => open = true,
                Relationship::Not => {}
            }
        }
    }
    found.sort();
    found.dedup();
    if open {
        return Classes::Open(found);
    }
    return Classes::Known(found);
}

fn path_reaches(
    hierarchy: Hierarchy<'_>,
    models: &Classes,
    path: &Path,
    step_reaches: impl Fn(&str, &Classes, &Classes) -> Option<Resolution>,
) -> Option<Resolution> {
    let Path::Named(steps) = path else {
        let next = related_classes(hierarchy.codebase(), models, "");
        return step_reaches("", models, &next)
            .map(|_| return Resolution::Unresolved(Unknown::Name));
    };
    let mut current = models.clone();
    let mut reached: Option<Resolution> = None;
    for step in steps {
        let next = related_classes(hierarchy.codebase(), &current, step);
        if let Some(found) = step_reaches(step, &current, &next) {
            reached = Some(reached.map_or(found, |kept| return kept.min(found)));
        }
        if next.known().is_empty() {
            break;
        }
        current = next;
    }
    return reached;
}

fn instantiates(
    hierarchy: Hierarchy<'_>,
    candidate: &str,
    owner: &str,
    method: &str,
    instantiation: &Instantiation,
) -> bool {
    if !hierarchy.is(candidate, MODEL) || !declares(hierarchy, candidate, owner, Some(method)) {
        return false;
    }
    return match instantiation {
        Instantiation::Always => true,
        Instantiation::WithTrait(basename) => hierarchy
            .codebase()
            .get_class_like(candidate.as_bytes())
            .is_some_and(|class| {
                return class
                    .all_parent_classes
                    .iter()
                    .chain(std::iter::once(&class.name))
                    .filter_map(|lineage| {
                        return hierarchy.codebase().get_class_like(lineage.as_bytes());
                    })
                    .flat_map(|lineage| return lineage.used_traits.iter())
                    .filter_map(|used| return hierarchy.codebase().get_class_like(used.as_bytes()))
                    .any(|used| {
                        return used
                            .original_name
                            .to_string()
                            .rsplit('\\')
                            .next()
                            .is_some_and(|name| return name == basename);
                    });
            }),
    };
}

fn listed(list: &[&str], member: &str) -> bool {
    return list
        .iter()
        .any(|name| return name.eq_ignore_ascii_case(member));
}

impl ModelUse {
    fn fetched(
        hierarchy: Hierarchy<'_>,
        occurrence: &Occurrence<'_>,
        reach: Reach,
        fetches: impl Fn(&Classes) -> Option<Resolution>,
    ) -> Option<Resolution> {
        return match occurrence {
            Occurrence::Called { member, query, .. } => {
                let called = listed(&RETRIEVING, member)
                    || reach == Reach::Executes && listed(&EXECUTING, member);
                called.then(|| return fetches(query)).flatten()
            }
            Occurrence::Implied(Implied::Attribute {
                models,
                key: Key::Named(key),
                usage,
            }) if usage.gets() => fetches(&related_classes(hierarchy.codebase(), models, key)),
            Occurrence::Implied(Implied::Relation { models, path }) => {
                path_reaches(hierarchy, models, path, |_, _, next| return fetches(next))
            }
            _ => None,
        };
    }

    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        occurrence: &Occurrence<'_>,
    ) -> Option<Resolution> {
        return match self {
            Self::Attribute {
                owner,
                method,
                name,
                uses,
                serialized,
            } => match occurrence {
                Occurrence::Implied(Implied::Attribute { models, key, usage }) => {
                    if !uses.meets(*usage) {
                        return None;
                    }
                    let named = name.names(key)?;
                    owned(hierarchy, models, owner, method.as_deref())
                        .map(|found| return found.max(named))
                }
                Occurrence::Implied(Implied::Serialized { models }) => {
                    let sure = (*serialized)?;
                    owned(hierarchy, models, owner, method.as_deref())
                        .map(|found| return found.max(sure))
                }
                _ => None,
            },
            Self::Relation { owner, name, sure } => {
                let reached = match occurrence {
                    Occurrence::Implied(Implied::Attribute { models, key, usage })
                        if usage.gets() =>
                    {
                        let named = match key {
                            Key::Named(key) => key
                                .eq_ignore_ascii_case(name)
                                .then_some(Resolution::Typed)?,
                            Key::Unknown => Resolution::Unresolved(Unknown::Name),
                        };
                        owned(hierarchy, models, owner, Some(name))
                            .map(|found| return found.max(named))
                    }
                    Occurrence::Implied(Implied::Relation { models, path }) => {
                        path_reaches(hierarchy, models, path, |step, current, _| {
                            if !step.is_empty() && !step.eq_ignore_ascii_case(name) {
                                return None;
                            }
                            return owned(hierarchy, current, owner, Some(name));
                        })
                    }
                    _ => None,
                };
                reached.map(|found| return found.max(*sure))
            }
            Self::Queried { model, reach, .. } => {
                Self::fetched(hierarchy, occurrence, *reach, |classes| {
                    return any_is(hierarchy, classes, model);
                })
            }
            Self::Instantiated {
                owner,
                method,
                instantiation,
                ..
            } => {
                let instantiating = |classes: &Classes| {
                    return classes.matching(|candidate| {
                        return instantiates(hierarchy, candidate, owner, method, instantiation);
                    });
                };
                match occurrence {
                    Occurrence::Created(created) => {
                        instantiating(&Classes::Known(created.to_vec()))
                    }
                    Occurrence::Called {
                        calling: Calling::Class,
                        receivers,
                        ..
                    } => instantiating(receivers),
                    Occurrence::Implied(Implied::Instantiates { classes }) => {
                        instantiating(classes)
                    }
                    _ => Self::fetched(hierarchy, occurrence, Reach::Retrieves, instantiating),
                }
            }
            Self::Serialized {
                owner,
                method,
                sure,
            } => match occurrence {
                Occurrence::Implied(Implied::Serialized { models }) => {
                    owned(hierarchy, models, owner, method.as_deref())
                        .map(|found| return found.max(*sure))
                }
                _ => None,
            },
        };
    }

    pub(crate) fn seed(&self) -> &str {
        return match self {
            Self::Attribute { owner, .. }
            | Self::Relation { owner, .. }
            | Self::Instantiated { owner, .. }
            | Self::Serialized { owner, .. } => owner,
            Self::Queried { model, .. } => model,
        };
    }

    pub(crate) fn needles(&self, codebase: &CodebaseMetadata) -> Vec<String> {
        let serializing = || {
            return SERIALIZING
                .iter()
                .map(|word| return (*word).to_owned())
                .chain([SERIALIZED.to_owned()]);
        };
        return match self {
            Self::Attribute {
                name, serialized, ..
            } => {
                let mut needles = name.needles();
                needles.push(UNKNOWN_NAME.to_owned());
                if serialized.is_some() {
                    needles.extend(serializing());
                }
                needles
            }
            Self::Relation { name, .. } => vec![name.clone(), UNKNOWN_NAME.to_owned()],
            Self::Queried {
                reach, relations, ..
            } => {
                let mut needles: Vec<String> = RETRIEVING
                    .iter()
                    .map(|word| return (*word).to_owned())
                    .collect();
                if *reach == Reach::Executes {
                    needles.extend(EXECUTING.iter().map(|word| return (*word).to_owned()));
                }
                needles.extend(relations.iter().cloned());
                needles
            }
            Self::Instantiated {
                owner, relations, ..
            } => {
                let mut needles: Vec<String> = RETRIEVING
                    .iter()
                    .map(|word| return (*word).to_owned())
                    .collect();
                needles.extend(relations.iter().cloned());
                needles.extend(
                    RELATION_DEFINITIONS
                        .iter()
                        .map(|word| return (*word).to_owned()),
                );
                needles.push(INSTANTIATED.to_owned());
                needles.push(crate::facts::NEW.to_owned());
                let hierarchy = Hierarchy(codebase);
                let models = codebase
                    .all_class_like_descendants
                    .get(&crate::eloquent::key(MODEL))
                    .into_iter()
                    .flatten()
                    .filter_map(|name| return codebase.get_class_like(name.as_bytes()))
                    .filter(|class| {
                        return declares(hierarchy, &class.original_name.to_string(), owner, None);
                    });
                let mut methods: Vec<String> = models
                    .flat_map(|class| {
                        return class
                            .methods
                            .iter()
                            .map(ToString::to_string)
                            .collect::<Vec<_>>();
                    })
                    .collect();
                methods.sort();
                needles.extend(methods);
                needles
            }
            Self::Serialized { .. } => serializing().collect(),
        };
    }
}

pub(super) fn fetching_relations(
    codebase: &CodebaseMetadata,
    fetched: impl Fn(&str) -> bool,
) -> Vec<String> {
    let mut found: Vec<String> = Vec::new();
    for model in crate::laravel::models(codebase) {
        for function in relations_of(codebase, &model) {
            let Relationship::Typed(related) = relationship(codebase, function) else {
                continue;
            };
            if related.iter().any(|related| return fetched(related)) {
                found.push(function.original_name.to_string());
            }
        }
    }
    found.sort();
    found.dedup();
    return found;
}
