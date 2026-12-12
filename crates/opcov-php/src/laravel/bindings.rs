use std::collections::BTreeMap;
use std::sync::Arc;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::iterable::TIterable;
use mago_codex::ttype::combiner::CombinerOptions;
use mago_codex::ttype::comparator::ComparisonResult;
use mago_codex::ttype::comparator::union_comparator::is_contained_by;
use mago_codex::ttype::union::TUnion;
use mago_codex::ttype::{combine_union_types, get_int, get_list, wrap_atomic};
use mago_span::Span;

use super::members::{named_objects, object, object_union};

pub(super) const CONTAINER: &[u8] = b"Illuminate\\Contracts\\Container\\Container";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Condition {
    Always,
    Conditional,
}

impl Condition {
    pub(super) const fn of(alternatives: usize, condition: Self) -> Self {
        return if alternatives > 1 {
            Self::Conditional
        } else {
            condition
        };
    }
}

#[derive(Debug, Clone, PartialEq)]
pub(super) enum Returned {
    Input,
    Type(TUnion),
    Unknown,
}

#[derive(Debug, Clone, PartialEq)]
pub(super) enum Produced {
    Type(TUnion),
    Resolve(String),
    Tagged(String),
    Each(Vec<String>),
    Unknown,
}

#[derive(Debug, Clone, PartialEq)]
pub(super) struct Bound {
    pub(super) produced: Produced,
    pub(super) condition: Condition,
}

#[derive(Debug, Clone, PartialEq)]
pub(super) struct Extender {
    pub(super) returns: Vec<Returned>,
    pub(super) condition: Condition,
    pub(super) closure: Option<Span>,
}

#[derive(Debug, Clone, Default, PartialEq)]
pub(super) struct Table {
    pub(super) bindings: BTreeMap<String, Vec<Bound>>,
    pub(super) attributed: BTreeMap<String, Vec<Bound>>,
    pub(super) extenders: BTreeMap<String, Vec<Extender>>,
    pub(super) aliases: BTreeMap<String, String>,
    pub(super) tags: BTreeMap<String, Vec<String>>,
    pub(super) contextual: BTreeMap<(String, String), Vec<Bound>>,
    pub(super) handlers: BTreeMap<String, Vec<Returned>>,
    pub(super) accessors: BTreeMap<String, String>,
    derived: BTreeMap<String, String>,
}

#[derive(Debug, Clone, PartialEq)]
struct Typed {
    union: TUnion,
    unique: bool,
}

fn combined(codebase: &CodebaseMetadata, left: &TUnion, right: &TUnion) -> TUnion {
    return combine_union_types(left, right, codebase, CombinerOptions::default());
}

fn either(codebase: &CodebaseMetadata, left: Option<Typed>, right: Typed) -> Typed {
    return match left {
        None => right,
        Some(left) => Typed {
            union: combined(codebase, &left.union, &right.union),
            unique: false,
        },
    };
}

pub(super) fn contained(codebase: &CodebaseMetadata, inner: &TUnion, outer: &TUnion) -> bool {
    return is_contained_by(
        codebase,
        inner,
        outer,
        false,
        false,
        false,
        &mut ComparisonResult::new(),
    );
}

pub(super) fn class_union(codebase: &CodebaseMetadata, name: &str) -> Option<TUnion> {
    return codebase
        .get_class_like(name.as_bytes())
        .filter(|class| {
            return class
                .original_name
                .as_bytes()
                .eq_ignore_ascii_case(name.trim_start_matches('\\').as_bytes());
        })
        .map(|class| return object_union(object(class.original_name, None)));
}

pub(super) fn known(union: &TUnion) -> Option<TUnion> {
    let untyped = union.types.is_empty() || union.types.iter().any(TAtomic::is_mixed);
    return (!untyped).then(|| return union.clone());
}

fn iterable_of(values: TUnion) -> TUnion {
    return wrap_atomic(TAtomic::Iterable(TIterable::new(
        Arc::new(get_int()),
        Arc::new(values),
    )));
}

impl Table {
    pub(super) fn bind(&mut self, abstract_: String, bound: Bound) {
        self.bindings.entry(abstract_).or_default().push(bound);
    }

    pub(super) fn contextual(&mut self, consumer: String, needs: String, bound: Bound) {
        self.contextual
            .entry((consumer, needs))
            .or_default()
            .push(bound);
    }

    fn canonical(&self, name: &str) -> Option<String> {
        let mut current = name;
        let mut seen: Vec<&str> = Vec::new();
        while let Some(next) = self.aliases.get(current) {
            if seen.contains(&next.as_str()) {
                return None;
            }
            seen.push(next);
            current = next;
        }
        return Some(current.to_owned());
    }

    pub(super) fn seal(&mut self, codebase: &CodebaseMetadata) {
        let mut extenders: BTreeMap<String, Vec<Extender>> = BTreeMap::new();
        for (abstract_, added) in std::mem::take(&mut self.extenders) {
            if let Some(canonical) = self.canonical(&abstract_) {
                extenders.entry(canonical).or_default().extend(added);
            }
        }
        self.extenders = extenders;
        let mut contextual: BTreeMap<(String, String), Vec<Bound>> = BTreeMap::new();
        for ((consumer, needs), added) in std::mem::take(&mut self.contextual) {
            if let (Some(consumer), Some(needs)) =
                (self.canonical(&consumer), self.canonical(&needs))
            {
                contextual
                    .entry((consumer, needs))
                    .or_default()
                    .extend(added);
            }
        }
        self.contextual = contextual;
        let mut groups: BTreeMap<String, Vec<String>> = BTreeMap::new();
        for alias in self.aliases.keys() {
            if let (Some(canonical), Some(class)) = (
                self.canonical(alias),
                codebase.get_class_like(alias.as_bytes()),
            ) {
                groups
                    .entry(canonical)
                    .or_default()
                    .push(class.original_name.to_string());
            }
        }
        self.derived = groups
            .into_iter()
            .filter_map(|(canonical, classes)| {
                let specific = classes.iter().find(|candidate| {
                    return classes.iter().all(|other| {
                        return candidate.eq_ignore_ascii_case(other)
                            || codebase.is_instance_of(candidate.as_bytes(), other.as_bytes());
                    });
                })?;
                return Some((canonical, specific.clone()));
            })
            .collect();
    }

    fn itself(&self, codebase: &CodebaseMetadata, canonical: &str) -> Option<Typed> {
        return class_union(codebase, canonical)
            .or_else(|| {
                return self
                    .derived
                    .get(canonical)
                    .and_then(|class| return class_union(codebase, class));
            })
            .map(|union| {
                return Typed {
                    union,
                    unique: true,
                };
            });
    }

    fn resolve_in(
        &self,
        codebase: &CodebaseMetadata,
        name: &str,
        stack: &mut Vec<String>,
    ) -> Option<Typed> {
        let canonical = self.canonical(name)?;
        if stack.contains(&canonical) {
            return None;
        }
        stack.push(canonical.clone());
        let built = self.built(codebase, &canonical, stack);
        stack.pop();
        return built.and_then(|built| return self.extended(codebase, &canonical, built));
    }

    fn built(
        &self,
        codebase: &CodebaseMetadata,
        canonical: &str,
        stack: &mut Vec<String>,
    ) -> Option<Typed> {
        return self
            .bindings
            .get(canonical)
            .or_else(|| return self.attributed.get(&canonical.to_ascii_lowercase()))
            .map_or_else(
                || return self.itself(codebase, canonical),
                |bounds| return self.alternatives(codebase, canonical, bounds, stack),
            );
    }

    fn alternatives(
        &self,
        codebase: &CodebaseMetadata,
        abstract_: &str,
        bounds: &[Bound],
        stack: &mut Vec<String>,
    ) -> Option<Typed> {
        let unique = matches!(
            bounds,
            [Bound {
                condition: Condition::Always,
                ..
            }]
        );
        let mut all: Option<Typed> = None;
        for bound in bounds {
            let produced = self.produced(codebase, abstract_, &bound.produced, stack)?;
            all = Some(either(codebase, all, produced));
        }
        return all.map(|typed| {
            return Typed {
                unique: unique && typed.unique,
                union: typed.union,
            };
        });
    }

    fn produced(
        &self,
        codebase: &CodebaseMetadata,
        abstract_: &str,
        produced: &Produced,
        stack: &mut Vec<String>,
    ) -> Option<Typed> {
        return match produced {
            Produced::Type(union) => Some(Typed {
                union: union.clone(),
                unique: true,
            }),
            Produced::Resolve(name) if self.canonical(name).as_deref() == Some(abstract_) => {
                self.itself(codebase, abstract_)
            }
            Produced::Resolve(name) => self.made_in(codebase, name, stack),
            Produced::Tagged(tag) => self.tagged_in(codebase, tag, stack).map(|values| {
                return Typed {
                    union: get_list(values),
                    unique: true,
                };
            }),
            Produced::Each(names) => {
                let mut all: Option<Typed> = None;
                for name in names {
                    let element = self.made_in(codebase, name, stack)?;
                    all = Some(either(codebase, all, element));
                }
                all
            }
            Produced::Unknown => None,
        };
    }

    fn extended(
        &self,
        codebase: &CodebaseMetadata,
        canonical: &str,
        built: Typed,
    ) -> Option<Typed> {
        return self.extended_until(codebase, canonical, built, None);
    }

    fn extended_until(
        &self,
        codebase: &CodebaseMetadata,
        canonical: &str,
        built: Typed,
        until: Option<Span>,
    ) -> Option<Typed> {
        let mut current = built;
        for extender in self.extenders.get(canonical).into_iter().flatten() {
            if until.is_some() && extender.closure == until {
                return Some(current);
            }
            let mut returned: Option<TUnion> = None;
            for value in &extender.returns {
                let union = match value {
                    Returned::Input => current.union.clone(),
                    Returned::Type(union) => union.clone(),
                    Returned::Unknown => return None,
                };
                returned = Some(returned.map_or_else(
                    || return union.clone(),
                    |previous| return combined(codebase, &previous, &union),
                ));
            }
            let returned = returned?;
            current = match extender.condition {
                Condition::Always => Typed {
                    union: returned,
                    unique: current.unique,
                },
                Condition::Conditional => Typed {
                    union: combined(codebase, &current.union, &returned),
                    unique: false,
                },
            };
        }
        return Some(current);
    }

    pub(super) fn extender_input(
        &self,
        codebase: &CodebaseMetadata,
        abstract_: &str,
        closure: Span,
    ) -> Option<TUnion> {
        let canonical = self.canonical(abstract_)?;
        let built = self.built(codebase, &canonical, &mut vec![canonical.clone()])?;
        return self
            .extended_until(codebase, &canonical, built, Some(closure))
            .map(|typed| return typed.union);
    }

    pub(super) fn subscribed(
        &self,
        codebase: &CodebaseMetadata,
        abstract_: &str,
    ) -> Option<TUnion> {
        return class_union(codebase, abstract_).or_else(|| return self.made(codebase, abstract_));
    }

    fn made_in(
        &self,
        codebase: &CodebaseMetadata,
        name: &str,
        stack: &mut Vec<String>,
    ) -> Option<Typed> {
        let resolved = self.resolve_in(codebase, name, stack);
        let Some(declared) = class_union(codebase, name) else {
            return resolved;
        };
        let spelled = codebase
            .get_class_like(name.as_bytes())
            .is_some_and(|class| {
                return class.original_name.as_bytes() == name.trim_start_matches('\\').as_bytes();
            });
        if !spelled && resolved.is_some() {
            return resolved;
        }
        return Some(
            resolved
                .filter(|typed| {
                    return typed.unique && contained(codebase, &typed.union, &declared);
                })
                .unwrap_or(Typed {
                    union: declared,
                    unique: true,
                }),
        );
    }

    fn tagged_in(
        &self,
        codebase: &CodebaseMetadata,
        tag: &str,
        stack: &mut Vec<String>,
    ) -> Option<TUnion> {
        let mut all: Option<TUnion> = None;
        for name in self.tags.get(tag)? {
            let element = self.made_in(codebase, name, stack)?.union;
            all = Some(all.map_or_else(
                || return element.clone(),
                |previous| return combined(codebase, &previous, &element),
            ));
        }
        return all;
    }

    pub(super) fn made(&self, codebase: &CodebaseMetadata, name: &str) -> Option<TUnion> {
        return self
            .made_in(codebase, name, &mut Vec::new())
            .map(|typed| return typed.union);
    }

    pub(super) fn tagged(&self, codebase: &CodebaseMetadata, tag: &str) -> Option<TUnion> {
        return self
            .tagged_in(codebase, tag, &mut Vec::new())
            .map(iterable_of);
    }

    pub(super) fn binds(&self, name: &str) -> bool {
        return self.canonical(name).is_some_and(|canonical| {
            return canonical != name
                || self.bindings.contains_key(&canonical)
                || self
                    .attributed
                    .contains_key(&canonical.to_ascii_lowercase());
        });
    }

    pub(super) fn extends(&self, name: &str) -> bool {
        return self
            .canonical(name)
            .is_none_or(|canonical| return self.extenders.contains_key(&canonical));
    }

    pub(super) fn binds_for(&self, consumer: &str, name: &str) -> bool {
        return self
            .canonical(consumer)
            .zip(self.canonical(name))
            .is_some_and(|key| {
                return self.contextual.contains_key(&key);
            });
    }

    pub(super) fn received(
        &self,
        codebase: &CodebaseMetadata,
        consumer: &str,
        needs: &str,
    ) -> Option<TUnion> {
        let consumer = self.canonical(consumer)?;
        let needs = self.canonical(needs)?;
        let bounds = self.contextual.get(&(consumer, needs.clone()))?;
        let stack = &mut vec![needs.clone()];
        return self
            .alternatives(codebase, &needs, bounds, stack)
            .and_then(|built| return self.extended(codebase, &needs, built))
            .map(|typed| return typed.union);
    }

    pub(super) fn handled(&self, attribute: &str) -> Option<&[Returned]> {
        return self
            .handlers
            .get(&attribute.to_ascii_lowercase())
            .map(Vec::as_slice);
    }

    pub(super) fn accessor(&self, facade: &str) -> Option<&str> {
        return self
            .accessors
            .get(&facade.to_ascii_lowercase())
            .map(String::as_str);
    }

    pub(super) fn classes(&self, codebase: &CodebaseMetadata, name: &str) -> Option<Vec<String>> {
        let union = self.made(codebase, name)?;
        let classes: Vec<String> = named_objects(&union)
            .map(|object| return object.name.to_string())
            .collect();
        return (!classes.is_empty() && classes.len() == union.types.len()).then_some(classes);
    }

    pub(super) fn is_container(&self, codebase: &CodebaseMetadata, class: &str) -> bool {
        let container = |class: &str| {
            return class.as_bytes().eq_ignore_ascii_case(CONTAINER)
                || codebase.is_instance_of(class.as_bytes(), CONTAINER);
        };
        if container(class) {
            return true;
        }
        return self
            .accessor(class)
            .and_then(|accessor| return self.classes(codebase, accessor))
            .is_some_and(|targets| return targets.iter().all(|target| return container(target)));
    }
}
