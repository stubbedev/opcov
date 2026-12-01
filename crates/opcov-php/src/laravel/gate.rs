use std::collections::{BTreeMap, BTreeSet};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::visibility::Visibility;
use mago_names::ResolvedNames;
use mago_syntax::cst::{
    Access, ArgumentList, Array, ArrayElement, ArrowFunction, AttributeList, Call, Class,
    ClassLikeConstantSelector, ClassLikeMemberSelector, Closure, Enum, Expression, Function,
    FunctionLikeParameterList, Hint, LegacyArray, Method, MethodCall, NullSafeMethodCall,
    PartialApplication, PartialArgument, Program, Property, PropertyItem, Return, Sequence,
    StaticMethodCall, Trait,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::facts::{case_value, real_method};
use crate::hierarchy::Hierarchy;
use crate::syntax::{argument_value, class_constant, is_this, string_literal};
use crate::target::Resolution;

const FACADE: &str = "Illuminate\\Support\\Facades\\Gate";
const ALIAS: &str = "Gate";
pub(crate) const GATE_CONTRACT: &str = "Illuminate\\Contracts\\Auth\\Access\\Gate";
const GATE: &str = "Illuminate\\Auth\\Access\\Gate";
const USE_POLICY: &str = "Illuminate\\Database\\Eloquent\\Attributes\\UsePolicy";
const AUTH_SERVICE_PROVIDER: &str =
    "Illuminate\\Foundation\\Support\\Providers\\AuthServiceProvider";
const AUTHORIZES_REQUESTS: &str = "Illuminate\\Foundation\\Auth\\Access\\AuthorizesRequests";
const APP: &[u8] = b"app";
const MAKE: &[u8] = b"make";
const POLICIES: &[u8] = b"$policies";
const RESOURCE_ABILITY_MAP: &str = "resourceAbilityMap";
const DEFINE: &[u8] = b"define";
const RESOURCE: &[u8] = b"resource";
const POLICY: &[u8] = b"policy";
const BEFORE: &[u8] = b"before";
const AFTER: &[u8] = b"after";
const GUESS: &[u8] = b"guessPolicyNamesUsing";
const INVOKE: &str = "__invoke";
const BEFORE_METHOD: &str = "before";
const LARAVEL_CALLBACK: char = '@';
const STATIC_CALLBACK: &str = "::";
const SEPARATOR: char = '\\';
const MODELS: &str = "\\Models\\";
const POLICIES_SEGMENT: &str = "\\Policies\\";
const MODEL_POLICIES: &str = "\\Models\\Policies\\";
const POLICY_SUFFIX: &str = "Policy";
const RESOURCE_ABILITIES: [(&str, &str); 5] = [
    ("viewAny", "viewAny"),
    ("view", "view"),
    ("create", "create"),
    ("update", "update"),
    ("delete", "delete"),
];
const RESOURCE_ABILITY_DEFAULTS: [(&str, &str); 7] = [
    ("index", "viewAny"),
    ("show", "view"),
    ("create", "create"),
    ("store", "create"),
    ("edit", "update"),
    ("update", "update"),
    ("destroy", "delete"),
];

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Named {
    Class(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum AbilityName {
    Literal(String),
    Case { class: String, case: String },
    Unknown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) enum Invocation {
    Policy,
    Direct,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
pub(crate) struct Callback {
    pub(crate) class: String,
    pub(crate) method: String,
    pub(crate) invocation: Invocation,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct Defined {
    ability: AbilityName,
    callback: Callback,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
struct Mapped {
    holder: Option<String>,
    subject: Named,
    policy: Named,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum ResourceMap {
    Read(Vec<(String, String)>),
    Unread,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Gate {
    mapped: BTreeSet<Mapped>,
    attributed: BTreeSet<(String, String)>,
    defined: BTreeSet<Defined>,
    callbacks: BTreeSet<Callback>,
    guesses: bool,
    resource_maps: BTreeMap<String, ResourceMap>,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Policy {
    Of(String),
    Any,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Abilities {
    pub(crate) names: Vec<String>,
    pub(crate) open: bool,
}

impl Abilities {
    pub(crate) const fn unknown() -> Self {
        return Self {
            names: Vec::new(),
            open: true,
        };
    }

    pub(crate) const fn of(names: Vec<String>) -> Self {
        return Self {
            open: names.is_empty(),
            names,
        };
    }
}

pub(crate) fn ability_method(ability: &str) -> String {
    if !ability.contains('-') {
        return ability.to_owned();
    }
    let studly: String = ability
        .split(['-', '_', ' '])
        .map(|word| {
            let mut characters = word.chars();
            return characters.next().map_or_else(String::new, |first| {
                return first.to_uppercase().chain(characters).collect();
            });
        })
        .collect();
    let mut characters = studly.chars();
    return characters.next().map_or_else(String::new, |first| {
        return first.to_lowercase().chain(characters).collect();
    });
}

pub(crate) fn public_method(hierarchy: Hierarchy<'_>, class: &str, method: &str) -> bool {
    return real_method(hierarchy.codebase(), class, method)
        .is_some_and(|(_, visibility)| return visibility == Visibility::Public);
}

const fn same(left: &str, right: &str) -> bool {
    return left.eq_ignore_ascii_case(right);
}

fn guessed_policies(class: &str) -> Vec<String> {
    let class = class.trim_start_matches(SEPARATOR);
    let (dirname, base) = class.rsplit_once(SEPARATOR).unwrap_or((".", class));
    let mut prefix = String::new();
    let mut candidates: Vec<String> = dirname
        .split(SEPARATOR)
        .map(|segment| {
            if !prefix.is_empty() {
                prefix.push(SEPARATOR);
            }
            prefix.push_str(segment);
            return format!("{prefix}{POLICIES_SEGMENT}{base}{POLICY_SUFFIX}");
        })
        .collect();
    if dirname.contains(MODELS) {
        candidates.push(format!(
            "{}\\{base}{POLICY_SUFFIX}",
            dirname.replace(MODELS, POLICIES_SEGMENT)
        ));
        candidates.push(format!(
            "{}\\{base}{POLICY_SUFFIX}",
            dirname.replace(MODELS, MODEL_POLICIES)
        ));
    }
    candidates.reverse();
    return candidates;
}

impl Gate {
    pub(crate) fn extend(&mut self, other: Self) {
        self.mapped.extend(other.mapped);
        self.attributed.extend(other.attributed);
        self.defined.extend(other.defined);
        self.callbacks.extend(other.callbacks);
        self.guesses |= other.guesses;
        for (class, map) in other.resource_maps {
            self.resource_maps.entry(class).or_insert(map);
        }
    }

    fn mappings<'g>(&'g self, hierarchy: Hierarchy<'g>) -> impl Iterator<Item = &'g Mapped> {
        return self.mapped.iter().filter(move |mapped| {
            return mapped.holder.as_deref().is_none_or(|holder| {
                return hierarchy.exists(holder) && hierarchy.is(holder, AUTH_SERVICE_PROVIDER);
            });
        });
    }

    fn attribute_of(&self, class: &str) -> Option<&str> {
        return self
            .attributed
            .iter()
            .find(|(subject, _)| return same(subject, class))
            .map(|(_, policy)| return policy.as_str());
    }

    fn named_policy(policy: &Named) -> Policy {
        return match policy {
            Named::Class(class) => Policy::Of(class.clone()),
            Named::Unknown => Policy::Any,
        };
    }

    pub(crate) fn policies_for(
        &self,
        hierarchy: Hierarchy<'_>,
        subject: &str,
    ) -> Vec<(Policy, Resolution)> {
        let mut found: Vec<(Policy, Resolution)> = Vec::new();
        for mapped in self.mappings(hierarchy) {
            match &mapped.subject {
                Named::Class(class) if same(class, subject) => {
                    found.push((Self::named_policy(&mapped.policy), Resolution::Typed));
                    return found;
                }
                Named::Class(_) => {}
                Named::Unknown => {
                    found.push((Self::named_policy(&mapped.policy), Resolution::ByName));
                }
            }
        }
        if let Some(policy) = self.attribute_of(subject) {
            found.push((Policy::Of(policy.to_owned()), Resolution::Typed));
            return found;
        }
        if self.guesses {
            found.push((Policy::Any, Resolution::ByName));
        } else if let Some(guessed) = guessed_policies(subject)
            .into_iter()
            .find(|candidate| return hierarchy.exists(candidate))
        {
            found.push((Policy::Of(guessed), Resolution::Typed));
            return found;
        }
        let parents =
            |ancestor: &str| return !same(ancestor, subject) && hierarchy.is(subject, ancestor);
        let inherited = self.mappings(hierarchy).find_map(|mapped| {
            return match &mapped.subject {
                Named::Class(class) if hierarchy.exists(class) && parents(class) => {
                    Some(Self::named_policy(&mapped.policy))
                }
                Named::Class(_) | Named::Unknown => None,
            };
        });
        let resolution = if self.guesses {
            Resolution::ByName
        } else {
            Resolution::Typed
        };
        if let Some(policy) = inherited {
            found.push((policy, resolution));
            return found;
        }
        let attributed = hierarchy
            .codebase()
            .get_class_like(subject.as_bytes())
            .into_iter()
            .flat_map(|metadata| return metadata.all_parent_classes.iter())
            .find_map(|parent| return self.attribute_of(&parent.to_string()));
        if let Some(policy) = attributed {
            found.push((Policy::Of(policy.to_owned()), resolution));
        }
        return found;
    }

    pub(crate) fn may_be_policy(&self, hierarchy: Hierarchy<'_>, class: &str) -> bool {
        if self.guesses
            || self.mappings(hierarchy).any(|mapped| {
                return match &mapped.policy {
                    Named::Class(policy) => same(policy, class),
                    Named::Unknown => true,
                };
            })
            || self
                .attributed
                .iter()
                .any(|(_, policy)| return same(policy, class))
        {
            return true;
        }
        let Some(base) = class
            .rsplit(SEPARATOR)
            .next()
            .and_then(|short| return short.strip_suffix(POLICY_SUFFIX))
        else {
            return false;
        };
        return hierarchy.codebase().class_likes.values().any(|metadata| {
            let name = metadata.original_name.to_string();
            return name
                .rsplit(SEPARATOR)
                .next()
                .is_some_and(|short| return same(short, base))
                && guessed_policies(&name)
                    .iter()
                    .any(|candidate| return same(candidate, class));
        });
    }

    pub(crate) fn policy_reaches(
        &self,
        hierarchy: Hierarchy<'_>,
        subject: &str,
        policy: &str,
    ) -> Option<Resolution> {
        return self
            .policies_for(hierarchy, subject)
            .into_iter()
            .filter_map(|(found, resolution)| {
                return match found {
                    Policy::Of(class) if same(&class, policy) => Some(resolution),
                    Policy::Of(_) => None,
                    Policy::Any => Some(Resolution::ByName),
                };
            })
            .min();
    }

    pub(crate) fn takes_over(
        &self,
        hierarchy: Hierarchy<'_>,
        subject: &str,
        ability: &str,
    ) -> Option<Resolution> {
        let method = ability_method(ability);
        return self
            .policies_for(hierarchy, subject)
            .into_iter()
            .filter_map(|(found, resolution)| {
                return match found {
                    Policy::Of(class) => {
                        public_method(hierarchy, &class, &method).then_some(resolution)
                    }
                    Policy::Any => Some(Resolution::ByName),
                };
            })
            .min();
    }

    pub(crate) fn abilities_calling(
        &self,
        hierarchy: Hierarchy<'_>,
        class: &str,
        method: &str,
    ) -> Vec<AbilityName> {
        return self
            .defined
            .iter()
            .filter(|defined| {
                let callback = &defined.callback;
                return same(&callback.method, method)
                    && hierarchy.exists(&callback.class)
                    && real_method(hierarchy.codebase(), &callback.class, &callback.method)
                        .is_some_and(|(declaring, _)| return same(declaring.as_str(), class));
            })
            .map(|defined| return defined.ability.clone())
            .collect();
    }

    pub(crate) fn defines(&self, hierarchy: Hierarchy<'_>, ability: &str) -> bool {
        return self.defined.iter().any(|defined| {
            return resolved_ability(hierarchy, &defined.ability).as_deref() == Some(ability);
        });
    }

    pub(crate) fn abilities_through_policy(&self, class: &str) -> Vec<AbilityName> {
        return self
            .defined
            .iter()
            .filter(|defined| {
                return defined.callback.invocation == Invocation::Policy
                    && same(&defined.callback.class, class);
            })
            .map(|defined| return defined.ability.clone())
            .collect();
    }

    pub(crate) fn intercepts(&self, hierarchy: Hierarchy<'_>, class: &str, method: &str) -> bool {
        return self.callbacks.iter().any(|callback| {
            return same(&callback.method, method)
                && hierarchy.exists(&callback.class)
                && real_method(hierarchy.codebase(), &callback.class, &callback.method)
                    .is_some_and(|(declaring, _)| return same(declaring.as_str(), class));
        });
    }

    pub(crate) fn resource_abilities(
        &self,
        hierarchy: Hierarchy<'_>,
        controller: &str,
    ) -> Option<Vec<(String, String)>> {
        let declaring = hierarchy
            .codebase()
            .get_declaring_method_class(controller.as_bytes(), RESOURCE_ABILITY_MAP.as_bytes())
            .map_or_else(
                || return AUTHORIZES_REQUESTS.to_owned(),
                |declaring| return declaring.to_string(),
            );
        if same(&declaring, AUTHORIZES_REQUESTS) {
            return Some(
                RESOURCE_ABILITY_DEFAULTS
                    .iter()
                    .map(|(method, ability)| return ((*method).to_owned(), (*ability).to_owned()))
                    .collect(),
            );
        }
        return match self
            .resource_maps
            .iter()
            .find(|(class, _)| return same(class, &declaring))
            .map(|(_, map)| return map)
        {
            Some(ResourceMap::Read(map)) => Some(map.clone()),
            Some(ResourceMap::Unread) | None => None,
        };
    }
}

impl Gate {
    pub(crate) fn checked(
        &self,
        hierarchy: Hierarchy<'_>,
        ability: &str,
        subject: Option<&str>,
    ) -> Vec<(String, String)> {
        let mut reached: Vec<(String, String)> = self
            .callbacks
            .iter()
            .map(|callback| return (callback.class.clone(), callback.method.clone()))
            .collect();
        let before = |class: &str, reached: &mut Vec<(String, String)>| {
            if public_method(hierarchy, class, BEFORE_METHOD) {
                reached.push((class.to_owned(), BEFORE_METHOD.to_owned()));
            }
        };
        let method = ability_method(ability);
        let policies: Vec<String> = subject
            .filter(|subject| return hierarchy.exists(subject))
            .into_iter()
            .flat_map(|subject| return self.policies_for(hierarchy, subject))
            .filter_map(|(policy, resolution)| {
                return match (policy, resolution) {
                    (Policy::Of(class), Resolution::Typed) => {
                        public_method(hierarchy, &class, &method).then_some(class)
                    }
                    (Policy::Of(_) | Policy::Any, _) => None,
                };
            })
            .collect();
        for policy in &policies {
            reached.push((policy.clone(), method.clone()));
            before(policy, &mut reached);
        }
        if policies.is_empty() {
            for defined in &self.defined {
                if resolved_ability(hierarchy, &defined.ability).as_deref() != Some(ability) {
                    continue;
                }
                let callback = &defined.callback;
                reached.push((callback.class.clone(), callback.method.clone()));
                if callback.invocation == Invocation::Policy {
                    before(&callback.class, &mut reached);
                }
            }
        }
        reached.sort();
        reached.dedup();
        return reached;
    }
}

fn snake(name: &str) -> String {
    let mut snaked = String::with_capacity(name.len());
    for (position, character) in name.chars().enumerate() {
        if character.is_uppercase() && position > 0 {
            snaked.push('_');
        }
        snaked.extend(character.to_lowercase());
    }
    return snaked;
}

fn parameter_class(method: &FunctionLikeMetadata, model: &str) -> Option<String> {
    let parameter = method.parameters.iter().find(|parameter| {
        let name = parameter.name.0.to_string();
        let name = name.trim_start_matches('$');
        return name == model || snake(name) == model;
    })?;
    return parameter
        .type_metadata
        .as_ref()?
        .type_union
        .types
        .iter()
        .find_map(|atomic| {
            return match atomic {
                TAtomic::Object(TObject::Named(named)) => Some(named.name.to_string()),
                _ => None,
            };
        });
}

pub(crate) fn bound_parameter(
    codebase: &CodebaseMetadata,
    class: &str,
    method: &str,
    model: &str,
) -> Option<String> {
    return parameter_class(
        codebase.get_method(class.as_bytes(), method.as_bytes())?,
        model,
    );
}

pub(crate) fn bound_by_actions(
    hierarchy: Hierarchy<'_>,
    controller: &str,
    model: &str,
) -> Vec<String> {
    let codebase = hierarchy.codebase();
    let bound: BTreeSet<String> = codebase
        .get_class_like(controller.as_bytes())
        .into_iter()
        .flat_map(|metadata| return metadata.declaring_method_ids.keys())
        .map(|method| return method.to_string())
        .filter(|method| return public_method(hierarchy, controller, method))
        .filter_map(|method| return bound_parameter(codebase, controller, &method, model))
        .collect();
    return bound.into_iter().collect();
}

pub(crate) fn resolved_ability(hierarchy: Hierarchy<'_>, ability: &AbilityName) -> Option<String> {
    return match ability {
        AbilityName::Literal(name) => Some(name.clone()),
        AbilityName::Case { class, case } => case_value(hierarchy.codebase(), class, case),
        AbilityName::Unknown => None,
    };
}

#[derive(Default)]
struct Collecting {
    gate: Gate,
    classes: Vec<Option<String>>,
    method: Option<String>,
    gates: Vec<Vec<Vec<u8>>>,
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

pub(crate) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Gate {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.gate;
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn is_gate(name: &str) -> bool {
    return [GATE_CONTRACT, GATE]
        .iter()
        .any(|gate| return same(gate, name));
}

fn elements<'a, 'arena>(expression: &'a Expression<'arena>) -> Option<&'a [ArrayElement<'arena>]> {
    return match expression.unparenthesized() {
        Expression::Array(Array { elements, .. })
        | Expression::LegacyArray(LegacyArray { elements, .. }) => Some(elements.as_slice()),
        _ => None,
    };
}

fn text_pairs(expression: &Expression<'_>) -> Option<Vec<(String, String)>> {
    return elements(expression)?
        .iter()
        .map(|element| {
            let ArrayElement::KeyValue(pair) = element else {
                return None;
            };
            return Some((string_literal(pair.key)?, string_literal(pair.value)?));
        })
        .collect();
}

impl Collector<'_, '_> {
    fn current(collecting: &Collecting) -> Option<String> {
        return collecting.classes.last().cloned().flatten();
    }

    fn class_name(&self, expression: &Expression<'_>, collecting: &Collecting) -> Option<String> {
        return match expression.unparenthesized() {
            Expression::Self_(_) | Expression::Static(_) => Self::current(collecting),
            Expression::Identifier(identifier) => Some(text(self.names.get(identifier))),
            other => class_constant(self.names, other)
                .or_else(|| return string_literal(other))
                .map(|class| return class.trim_start_matches(SEPARATOR).to_owned()),
        };
    }

    fn class_of(&self, expression: &Expression<'_>, collecting: &Collecting) -> Named {
        let expression = expression.unparenthesized();
        if let Expression::Access(Access::ClassConstant(access)) = expression
            && let ClassLikeConstantSelector::Identifier(constant) = &access.constant
            && constant.value.eq_ignore_ascii_case(b"class")
        {
            return self
                .class_name(access.class, collecting)
                .map_or(Named::Unknown, Named::Class);
        }
        return string_literal(expression).map_or(Named::Unknown, |class| {
            return Named::Class(class.trim_start_matches(SEPARATOR).to_owned());
        });
    }

    fn ability(&self, expression: &Expression<'_>) -> AbilityName {
        let expression = expression.unparenthesized();
        if let Some(name) = string_literal(expression) {
            return AbilityName::Literal(name);
        }
        if let Expression::Access(Access::ClassConstant(access)) = expression
            && let (ClassLikeConstantSelector::Identifier(case), Expression::Identifier(class)) =
                (&access.constant, access.class)
        {
            return AbilityName::Case {
                class: text(self.names.get(class)),
                case: text(case.value),
            };
        }
        return AbilityName::Unknown;
    }

    fn text_callback(text: &str, invocation_of_class: Invocation) -> Option<Callback> {
        let text = text.trim_start_matches(SEPARATOR);
        if let Some((class, method)) = text.split_once(LARAVEL_CALLBACK) {
            return Some(Callback {
                class: class.to_owned(),
                method: method.to_owned(),
                invocation: Invocation::Policy,
            });
        }
        if let Some((class, method)) = text.split_once(STATIC_CALLBACK) {
            return Some(Callback {
                class: class.to_owned(),
                method: method.to_owned(),
                invocation: Invocation::Direct,
            });
        }
        return (invocation_of_class == Invocation::Policy).then(|| {
            return Callback {
                class: text.to_owned(),
                method: INVOKE.to_owned(),
                invocation: Invocation::Policy,
            };
        });
    }

    fn callback(
        &self,
        expression: &Expression<'_>,
        strings: Invocation,
        collecting: &Collecting,
    ) -> Option<Callback> {
        let expression = expression.unparenthesized();
        if let Some(elements) = elements(expression) {
            let [ArrayElement::Value(holder), ArrayElement::Value(method)] = elements else {
                return None;
            };
            let method = string_literal(method.value)?;
            if is_this(holder.value) {
                return Some(Callback {
                    class: Self::current(collecting)?,
                    method,
                    invocation: Invocation::Direct,
                });
            }
            if let Expression::Instantiation(instantiation) = holder.value.unparenthesized() {
                return Some(Callback {
                    class: self.class_name(instantiation.class, collecting)?,
                    method,
                    invocation: Invocation::Direct,
                });
            }
            let Named::Class(class) = self.class_of(holder.value, collecting) else {
                return None;
            };
            return Some(Callback {
                class,
                method,
                invocation: strings,
            });
        }
        return match expression {
            Expression::Instantiation(instantiation) => Some(Callback {
                class: self.class_name(instantiation.class, collecting)?,
                method: INVOKE.to_owned(),
                invocation: Invocation::Direct,
            }),
            Expression::PartialApplication(PartialApplication::Method(application)) => {
                let ClassLikeMemberSelector::Identifier(method) = &application.method else {
                    return None;
                };
                if !is_this(application.object) {
                    return None;
                }
                Some(Callback {
                    class: Self::current(collecting)?,
                    method: text(method.value),
                    invocation: Invocation::Direct,
                })
            }
            Expression::PartialApplication(PartialApplication::StaticMethod(application)) => {
                let ClassLikeMemberSelector::Identifier(method) = &application.method else {
                    return None;
                };
                Some(Callback {
                    class: self.class_name(application.class, collecting)?,
                    method: text(method.value),
                    invocation: Invocation::Direct,
                })
            }
            other => match self.class_of(other, collecting) {
                Named::Class(class) => Self::text_callback(&class, strings),
                Named::Unknown => None,
            },
        };
    }

    fn arguments<'a, 'arena>(arguments: &'a ArgumentList<'arena>) -> Vec<&'a Expression<'arena>> {
        return arguments.arguments.iter().map(argument_value).collect();
    }

    fn register(&self, method: &[u8], arguments: &ArgumentList<'_>, collecting: &mut Collecting) {
        let values = Self::arguments(arguments);
        if method.eq_ignore_ascii_case(DEFINE) {
            let (Some(ability), Some(callback)) = (values.first(), values.get(1)) else {
                return;
            };
            let ability = self.ability(ability);
            if let Some(callback) = self.callback(callback, Invocation::Policy, collecting) {
                collecting
                    .gate
                    .defined
                    .insert(Defined { ability, callback });
            }
        } else if method.eq_ignore_ascii_case(RESOURCE) {
            let (Some(name), Some(class)) = (values.first(), values.get(1)) else {
                return;
            };
            let Named::Class(class) = self.class_of(class, collecting) else {
                return;
            };
            let name = string_literal(name.unparenthesized());
            let abilities = values.get(2).map_or_else(
                || {
                    return Some(
                        RESOURCE_ABILITIES
                            .iter()
                            .map(|(ability, method)| {
                                return ((*ability).to_owned(), (*method).to_owned());
                            })
                            .collect(),
                    );
                },
                |abilities| return text_pairs(abilities),
            );
            let Some(abilities) = abilities else {
                return;
            };
            for (ability, method) in abilities {
                collecting.gate.defined.insert(Defined {
                    ability: name.as_ref().map_or(AbilityName::Unknown, |name| {
                        return AbilityName::Literal(format!("{name}.{ability}"));
                    }),
                    callback: Callback {
                        class: class.clone(),
                        method,
                        invocation: Invocation::Policy,
                    },
                });
            }
        } else if method.eq_ignore_ascii_case(POLICY) {
            let (Some(subject), Some(policy)) = (values.first(), values.get(1)) else {
                return;
            };
            collecting.gate.mapped.insert(Mapped {
                holder: None,
                subject: self.class_of(subject, collecting),
                policy: self.class_of(policy, collecting),
            });
        } else if method.eq_ignore_ascii_case(BEFORE) || method.eq_ignore_ascii_case(AFTER) {
            if let Some(callback) = values
                .first()
                .and_then(|callback| return self.callback(callback, Invocation::Direct, collecting))
            {
                collecting.gate.callbacks.insert(callback);
            }
        } else if method.eq_ignore_ascii_case(GUESS) {
            collecting.gate.guesses = true;
        }
    }

    fn names_gate(&self, expression: &Expression<'_>, collecting: &Collecting) -> bool {
        return match expression.unparenthesized() {
            Expression::Variable(mago_syntax::cst::Variable::Direct(variable)) => collecting
                .gates
                .last()
                .is_some_and(|gates| return gates.iter().any(|gate| return gate == variable.name)),
            Expression::Call(Call::Function(call)) => {
                let Expression::Identifier(function) = call.function else {
                    return false;
                };
                let local = function.value();
                let named = local
                    .rsplit(|byte| return *byte == b'\\')
                    .next()
                    .unwrap_or(local);
                named.eq_ignore_ascii_case(APP)
                    && self.resolves_gate(&call.argument_list, collecting)
            }
            Expression::Call(Call::Method(call)) => {
                matches!(&call.method, ClassLikeMemberSelector::Identifier(method) if method.value.eq_ignore_ascii_case(MAKE))
                    && self.resolves_gate(&call.argument_list, collecting)
            }
            _ => false,
        };
    }

    fn resolves_gate(&self, arguments: &ArgumentList<'_>, collecting: &Collecting) -> bool {
        return arguments
            .arguments
            .first()
            .map(argument_value)
            .is_some_and(|value| {
                return matches!(self.class_of(value, collecting), Named::Class(class) if is_gate(&class));
            });
    }

    fn instance_call(
        &self,
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        arguments: &ArgumentList<'_>,
        collecting: &mut Collecting,
    ) {
        let ClassLikeMemberSelector::Identifier(method) = selector else {
            return;
        };
        if self.names_gate(object, collecting) {
            self.register(method.value, arguments, collecting);
        }
    }

    fn gates_of(&self, parameters: &FunctionLikeParameterList<'_>) -> Vec<Vec<u8>> {
        return parameters
            .parameters
            .iter()
            .filter(|parameter| {
                return matches!(&parameter.hint, Some(Hint::Identifier(identifier)) if is_gate(&text(self.names.get(identifier))));
            })
            .map(|parameter| return parameter.variable.name.to_vec())
            .collect();
    }

    fn attributes(
        &self,
        lists: &Sequence<'_, AttributeList<'_>>,
        class: &str,
        collecting: &mut Collecting,
    ) {
        for attribute in lists.iter().flat_map(|list| return list.attributes.iter()) {
            if !same(&text(self.names.get(&attribute.name)), USE_POLICY) {
                continue;
            }
            let policy = attribute
                .argument_list
                .iter()
                .flat_map(|list| return list.arguments.iter())
                .find_map(|argument| {
                    return match argument {
                        PartialArgument::Positional(positional) => Some(positional.value),
                        PartialArgument::Named(named) => Some(named.value),
                        PartialArgument::NamedPlaceholder(_)
                        | PartialArgument::Placeholder(_)
                        | PartialArgument::VariadicPlaceholder(_) => None,
                    };
                })
                .map(|value| return self.class_of(value, collecting));
            if let Some(Named::Class(policy)) = policy {
                collecting
                    .gate
                    .attributed
                    .insert((class.to_owned(), policy));
            }
        }
    }

    fn enter(
        &self,
        name: &mago_syntax::cst::LocalIdentifier<'_>,
        collecting: &mut Collecting,
    ) -> String {
        let class = text(self.names.resolve(name).unwrap_or(name.value));
        collecting.classes.push(Some(class.clone()));
        return class;
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        let name = self.enter(&class.name, collecting);
        self.attributes(&class.attribute_lists, &name, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, collecting: &mut Collecting) {
        self.enter(&used.name, collecting);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, collecting: &mut Collecting) {
        self.enter(&enumeration.name, collecting);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast mago_syntax::cst::AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = Some(text(method.name.value));
        collecting.gates.push(self.gates_of(&method.parameter_list));
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, collecting: &mut Collecting) {
        collecting.method = None;
        collecting.gates.pop();
    }

    fn walk_in_function(&self, function: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting
            .gates
            .push(self.gates_of(&function.parameter_list));
    }

    fn walk_out_function(&self, _: &'ast Function<'arena>, collecting: &mut Collecting) {
        collecting.gates.pop();
    }

    fn walk_in_closure(&self, closure: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting
            .gates
            .push(self.gates_of(&closure.parameter_list));
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, collecting: &mut Collecting) {
        collecting.gates.pop();
    }

    fn walk_in_arrow_function(
        &self,
        arrow: &'ast ArrowFunction<'arena>,
        collecting: &mut Collecting,
    ) {
        let mut gates = self.gates_of(&arrow.parameter_list);
        gates.extend(collecting.gates.last().cloned().unwrap_or_default());
        collecting.gates.push(gates);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, collecting: &mut Collecting) {
        collecting.gates.pop();
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, collecting: &mut Collecting) {
        let (Some(class), Some(method), 1) = (
            Self::current(collecting),
            collecting.method.as_deref(),
            collecting.gates.len(),
        ) else {
            return;
        };
        if !same(method, RESOURCE_ABILITY_MAP) {
            return;
        }
        let map = statement
            .value
            .and_then(text_pairs)
            .map_or(ResourceMap::Unread, ResourceMap::Read);
        let entry = collecting
            .gate
            .resource_maps
            .entry(class)
            .or_insert_with(|| return map.clone());
        if *entry != map {
            *entry = ResourceMap::Unread;
        }
    }

    fn walk_in_property(&self, property: &'ast Property<'arena>, collecting: &mut Collecting) {
        let (Property::Plain(plain), Some(class)) = (property, Self::current(collecting)) else {
            return;
        };
        for item in &plain.items {
            let PropertyItem::Concrete(concrete) = item else {
                continue;
            };
            if concrete.variable.name != POLICIES {
                continue;
            }
            for element in elements(concrete.value).unwrap_or_default() {
                let ArrayElement::KeyValue(pair) = element else {
                    continue;
                };
                collecting.gate.mapped.insert(Mapped {
                    holder: Some(class.clone()),
                    subject: self.class_of(pair.key, collecting),
                    policy: self.class_of(pair.value, collecting),
                });
            }
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        self.instance_call(call.object, &call.method, &call.argument_list, collecting);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        self.instance_call(call.object, &call.method, &call.argument_list, collecting);
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let (Expression::Identifier(class), ClassLikeMemberSelector::Identifier(method)) =
            (call.class, &call.method)
        else {
            return;
        };
        let class = text(self.names.get(class));
        if same(&class, FACADE) || same(&class, ALIAS) {
            self.register(method.value, &call.argument_list, collecting);
        }
    }
}
