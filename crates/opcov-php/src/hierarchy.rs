use std::collections::BTreeMap;

use mago_codex::metadata::CodebaseMetadata;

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

    pub(crate) fn access(self, kind: Kind, class: &str, member: &str) -> Access {
        let codebase = self.0;
        let class = class.as_bytes();
        let private = match kind {
            Kind::Method => codebase
                .get_declaring_method(class, member.as_bytes())
                .and_then(|method| return method.method_metadata.as_ref())
                .filter(|method| return method.visibility.is_private())
                .and_then(|_| return codebase.get_declaring_method_class(class, member.as_bytes())),
            Kind::Property => {
                let property = format!("${member}");
                codebase
                    .get_declaring_property(class, property.as_bytes())
                    .filter(|declared| return declared.read_visibility.is_private())
                    .and_then(|_| {
                        return codebase.get_declaring_property_class(class, property.as_bytes());
                    })
            }
            Kind::Constant => codebase
                .get_class_constant(class, member.as_bytes())
                .filter(|constant| return constant.visibility.is_private())
                .and_then(|_| return codebase.get_class_like(class))
                .map(|declaring| return declaring.original_name),
            Kind::Function | Kind::GlobalConstant | Kind::View => None,
        };
        return private.map_or(Access::Shared, |declaring| {
            return Access::Private(declaring.to_string());
        });
    }

    pub(crate) fn sees(self, scope: Option<&str>, access: &Access) -> bool {
        let Access::Private(declaring) = access else {
            return true;
        };
        return scope.is_some_and(|scope| {
            return scope.eq_ignore_ascii_case(declaring)
                || self.is_trait(declaring) && self.uses_trait(scope, declaring);
        });
    }
}
