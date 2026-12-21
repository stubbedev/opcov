use std::collections::{BTreeMap, BTreeSet};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::visibility::Visibility;
use mago_word::ascii_lowercase_word;

use crate::target::Kind;

pub(crate) type TraitUsers = BTreeMap<String, Vec<String>>;

pub(crate) fn trait_users(codebase: &CodebaseMetadata) -> TraitUsers {
    let mut users = TraitUsers::new();
    let mut classes: Vec<_> = codebase.class_likes.values().collect();
    classes.sort_by_key(|class| return class.name);
    for class in classes {
        let mut used: Vec<String> = class
            .used_traits
            .iter()
            .map(|used| return used.to_string().to_ascii_lowercase())
            .collect();
        used.sort();
        for trait_name in used {
            users
                .entry(trait_name)
                .or_default()
                .push(class.original_name.to_string());
        }
    }
    return users;
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Access {
    Shared,
    Private(String),
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Scoped {
    Class(String),
    Derived(String),
    Unbound,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Scope<'s> {
    Class(&'s str),
    Derived(&'s str),
    Outside,
    Unbound,
}

impl<'s> Scope<'s> {
    pub(crate) const fn of(class: Option<&'s str>) -> Self {
        return match class {
            Some(class) => Self::Class(class),
            None => Self::Outside,
        };
    }

    pub(crate) fn stored(scoped: Option<&'s Scoped>) -> Self {
        return match scoped {
            Some(Scoped::Class(class)) => Self::Class(class),
            Some(Scoped::Derived(base)) => Self::Derived(base),
            Some(Scoped::Unbound) => Self::Unbound,
            None => Self::Outside,
        };
    }

    pub(crate) const fn class(self) -> Option<&'s str> {
        return match self {
            Self::Class(class) | Self::Derived(class) => Some(class),
            Self::Outside | Self::Unbound => None,
        };
    }

    pub(crate) fn persisted(self) -> Option<Scoped> {
        return match self {
            Self::Class(class) => Some(Scoped::Class(class.to_owned())),
            Self::Derived(base) => Some(Scoped::Derived(base.to_owned())),
            Self::Unbound => Some(Scoped::Unbound),
            Self::Outside => None,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Audience {
    Everyone,
    Family(Vec<String>),
    Own(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Reaching {
    Any,
    Classes(BTreeSet<String>),
}

impl Reaching {
    pub(crate) const fn any() -> Self {
        return Self::Any;
    }

    pub(crate) const fn nothing() -> Self {
        return Self::Classes(BTreeSet::new());
    }

    pub(crate) fn whole(class: Option<&str>, hierarchy: Hierarchy<'_>) -> Self {
        let Some(class) = class.filter(|class| {
            return hierarchy.exists(class) && !hierarchy.is_trait(class);
        }) else {
            return Self::Any;
        };
        return Self::Classes(BTreeSet::from([class.to_owned()]));
    }

    pub(crate) fn new(classes: &[String], hierarchy: Hierarchy<'_>) -> Self {
        if classes.is_empty()
            || classes.iter().any(|class| {
                return !hierarchy.exists(class) || hierarchy.is_trait(class);
            })
        {
            return Self::Any;
        }
        return Self::Classes(classes.iter().map(Clone::clone).collect());
    }

    pub(crate) const fn is_empty(&self) -> bool {
        return matches!(self, Self::Classes(classes) if classes.is_empty());
    }

    pub(crate) fn meet(&self, other: &Self, hierarchy: Hierarchy<'_>) -> Self {
        let (left, right) = match (self, other) {
            (Self::Any, other) => return other.clone(),
            (this, Self::Any) => return this.clone(),
            (Self::Classes(left), Self::Classes(right)) => (left, right),
        };
        let mut met = BTreeSet::new();
        for left in left {
            for right in right {
                if hierarchy.is(left, right) {
                    met.insert(left.clone());
                } else if hierarchy.is(right, left) {
                    met.insert(right.clone());
                }
            }
        }
        return Self::Classes(met);
    }

    pub(crate) fn retain(&mut self, keep: impl Fn(&str) -> bool) {
        if let Self::Classes(classes) = self {
            classes.retain(|class| return keep(class));
        }
    }

    pub(crate) fn join(&mut self, other: &Self, hierarchy: Hierarchy<'_>) {
        let Self::Classes(kept) = self else {
            return;
        };
        let Self::Classes(other) = other else {
            *self = Self::Any;
            return;
        };
        for class in other {
            if kept
                .iter()
                .any(|existing| return hierarchy.is(class, existing))
            {
                continue;
            }
            kept.retain(|existing| return !hierarchy.is(existing, class));
            kept.insert(class.clone());
        }
    }
}

#[derive(Clone, Copy)]
pub(crate) struct Hierarchy<'c>(pub(crate) &'c CodebaseMetadata);

impl<'c> Hierarchy<'c> {
    pub(crate) const fn codebase(self) -> &'c CodebaseMetadata {
        return self.0;
    }

    pub(crate) fn exists(self, class: &str) -> bool {
        return self.0.class_like_exists(class.as_bytes());
    }

    pub(crate) fn is(self, child: &str, parent: &str) -> bool {
        return child.eq_ignore_ascii_case(parent)
            || self.0.is_instance_of(child.as_bytes(), parent.as_bytes());
    }

    pub(crate) fn is_trait(self, class: &str) -> bool {
        return self.0.trait_exists(class.as_bytes());
    }

    pub(crate) fn uses_trait(self, class: &str, used: &str) -> bool {
        if self.0.class_uses_trait(class.as_bytes(), used.as_bytes()) {
            return true;
        }
        return self
            .0
            .get_class_like(class.as_bytes())
            .is_some_and(|metadata| {
                return metadata.all_parent_classes.iter().any(|parent| {
                    return self.0.class_uses_trait(parent.as_bytes(), used.as_bytes());
                });
            });
    }

    pub(crate) fn runs(self, runtime: &str, class: &str, method: &str) -> bool {
        if self.is_trait(class) {
            return true;
        }
        let declaring = |class: &str| {
            return self
                .0
                .get_declaring_method_class(class.as_bytes(), method.as_bytes());
        };
        return declaring(class).is_none_or(|body| {
            return declaring(runtime).is_some_and(|runs| return runs == body);
        });
    }

    fn declared(self, kind: Kind, class: &str, member: &str) -> Option<(Visibility, String)> {
        let codebase = self.0;
        let class = class.as_bytes();
        return match kind {
            Kind::Method => {
                let visibility = codebase
                    .get_declaring_method(class, member.as_bytes())?
                    .method_metadata
                    .as_ref()?
                    .visibility;
                let declaring = codebase.get_declaring_method_class(class, member.as_bytes())?;
                Some((visibility, declaring.to_string()))
            }
            Kind::Property => {
                let property = format!("${member}");
                let visibility = codebase
                    .get_declaring_property(class, property.as_bytes())?
                    .read_visibility;
                let declaring =
                    codebase.get_declaring_property_class(class, property.as_bytes())?;
                Some((visibility, declaring.to_string()))
            }
            Kind::Constant => {
                let visibility = codebase
                    .get_class_constant(class, member.as_bytes())?
                    .visibility;
                let declaring = codebase.get_class_like(class)?.original_name;
                Some((visibility, declaring.to_string()))
            }
            Kind::Function | Kind::GlobalConstant | Kind::View => None,
        };
    }

    pub(crate) fn access(self, kind: Kind, class: &str, member: &str) -> Access {
        return match self.declared(kind, class, member) {
            Some((Visibility::Private, declaring)) => Access::Private(declaring),
            _ => Access::Shared,
        };
    }

    pub(crate) fn audience(self, kind: Kind, class: &str, member: &str) -> Audience {
        return self.declared(kind, class, member).map_or(
            Audience::Everyone,
            |(visibility, declaring)| {
                return self.audience_of(kind, class, member, visibility, declaring);
            },
        );
    }

    pub(crate) fn audience_of(
        self,
        kind: Kind,
        class: &str,
        member: &str,
        visibility: Visibility,
        declaring: String,
    ) -> Audience {
        return match visibility {
            Visibility::Public => Audience::Everyone,
            Visibility::Private => Audience::Own(declaring),
            Visibility::Protected => Audience::Family(self.family(kind, class, member, declaring)),
        };
    }

    fn family(self, kind: Kind, class: &str, member: &str, declaring: String) -> Vec<String> {
        let root = if kind == Kind::Constant {
            declaring
        } else {
            self.root(kind, class, member)
        };
        if !self.is_trait(&root) {
            return vec![root];
        }
        let lowered = ascii_lowercase_word(root.as_bytes());
        let mut family: Vec<String> = self
            .0
            .class_likes
            .values()
            .filter(|metadata| return metadata.used_traits.contains(&lowered))
            .map(|metadata| {
                let user = metadata.original_name.to_string();
                if kind == Kind::Constant {
                    return user;
                }
                return self.root(kind, &user, member);
            })
            .collect();
        family.push(root);
        family.sort();
        family.dedup();
        return family;
    }

    fn root(self, kind: Kind, class: &str, member: &str) -> String {
        let Some(metadata) = self.0.get_class_like(class.as_bytes()) else {
            return class.to_owned();
        };
        return metadata
            .all_parent_classes
            .iter()
            .filter_map(|parent| return self.0.get_class_like(parent.as_bytes()))
            .filter(|parent| {
                return self
                    .declared(kind, &parent.original_name.to_string(), member)
                    .is_some_and(|(visibility, _)| return !visibility.is_private());
            })
            .min_by_key(|parent| return parent.all_parent_classes.len())
            .unwrap_or(metadata)
            .original_name
            .to_string();
    }

    pub(crate) fn sees(self, scope: Scope<'_>, audience: &Audience) -> bool {
        let scope = match (scope, audience) {
            (_, Audience::Everyone) | (Scope::Unbound, _) => return true,
            (Scope::Outside, _) | (Scope::Derived(_), Audience::Own(_)) => return false,
            (Scope::Derived(base), Audience::Family(roots)) => {
                return roots.iter().any(|root| {
                    return self.is(base, root)
                        || self.is_trait(root) && self.uses_trait(base, root);
                });
            }
            (Scope::Class(scope), _) => scope,
        };
        return match audience {
            Audience::Everyone => true,
            Audience::Own(declaring) => {
                scope.eq_ignore_ascii_case(declaring)
                    || self.is_trait(declaring) && self.uses_trait(scope, declaring)
            }
            Audience::Family(roots) => roots.iter().any(|root| {
                return self.is(scope, root)
                    || self.is(root, scope)
                    || self.is_trait(root) && self.uses_trait(scope, root);
            }),
        };
    }
}
