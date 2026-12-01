use std::collections::{BTreeMap, BTreeSet};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;

use super::configuration::{entries, field};
use super::families::AUTH;
use super::{Extension, Registrations};
use crate::laravel::values::{Key, Possible, Value};
use crate::types::union_of;

const GUARDS: &str = "auth.guards";
const PROVIDERS: &str = "auth.providers";
const DEFAULT_PROVIDER: &str = "auth.defaults.provider";
const DRIVER: &str = "driver";
const PROVIDER: &str = "provider";
const MODEL: &str = "model";
const BUILT_IN_GUARDS: [&str; 2] = ["session", "token"];
const ELOQUENT_PROVIDER: &str = "eloquent";

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Authenticated {
    guards: BTreeMap<String, Option<TUnion>>,
    every: Option<TUnion>,
}

impl Authenticated {
    pub(crate) fn named(&self, guard: &str) -> Option<&TUnion> {
        return self.guards.get(guard).and_then(Option::as_ref);
    }

    pub(crate) const fn any(&self) -> Option<&TUnion> {
        return self.every.as_ref();
    }
}

fn texts(possible: &Possible) -> Option<Vec<String>> {
    let mut found = Vec::new();
    for value in possible.iter() {
        let Value::Text(text) = value else {
            return None;
        };
        found.push(text.clone());
    }
    return (!found.is_empty()).then_some(found);
}

struct Reading<'r> {
    codebase: &'r CodebaseMetadata,
    registrations: &'r Registrations,
    guard_drivers: BTreeSet<String>,
    provider_drivers: BTreeSet<String>,
    providers: Vec<(Key, Possible)>,
}

impl Reading<'_> {
    fn model(&self, provider: &str) -> Option<Vec<TAtomic>> {
        let mut found = Possible::default();
        for (key, value) in &self.providers {
            match key {
                Key::Text(name) if name == provider => found.join(value.clone()),
                Key::Unknown => return None,
                Key::Text(_) | Key::Int(_) => {}
            }
        }
        let drivers = texts(&field(&found, DRIVER))?;
        if drivers.iter().any(|driver| {
            return driver != ELOQUENT_PROVIDER || self.provider_drivers.contains(driver);
        }) {
            return None;
        }
        return texts(&field(&found, MODEL))?
            .iter()
            .map(|model| {
                let class = self.codebase.get_class_like(model.as_bytes())?;
                return Some(TAtomic::Object(TObject::Named(TNamedObject::new(
                    class.original_name,
                ))));
            })
            .collect();
    }

    fn guard(&self, value: &Possible) -> Option<TUnion> {
        let drivers = texts(&field(value, DRIVER))?;
        if drivers.iter().any(|driver| {
            return !BUILT_IN_GUARDS.contains(&driver.as_str())
                || self.guard_drivers.contains(driver);
        }) {
            return None;
        }
        let provider = field(value, PROVIDER).map(|named| {
            return match named {
                Value::Null => self.registrations.configured(DEFAULT_PROVIDER),
                other => Possible::of(other.clone()),
            };
        });
        let mut atomics = vec![TAtomic::Null];
        for provider in texts(&provider)? {
            atomics.extend(self.model(&provider)?);
        }
        return union_of(atomics);
    }
}

impl Registrations {
    pub(crate) fn authenticated(&self, codebase: &CodebaseMetadata) -> Authenticated {
        let (Some(guard_drivers), Some(provider_drivers)) = (
            self.extended(&AUTH, &[Extension::Driver, Extension::RequestGuard]),
            self.extended(&AUTH, &[Extension::UserProvider]),
        ) else {
            return Authenticated::default();
        };
        let reading = Reading {
            codebase,
            registrations: self,
            guard_drivers,
            provider_drivers,
            providers: entries(&self.configured(PROVIDERS)),
        };
        let mut guards = BTreeMap::new();
        let mut decided = true;
        for (key, value) in entries(&self.configured(GUARDS)) {
            let Key::Text(name) = key else {
                decided = false;
                continue;
            };
            let typed = reading.guard(&value);
            decided &= typed.is_some();
            guards.insert(name, typed);
        }
        let every = if decided {
            let atomics: Vec<TAtomic> = guards
                .values()
                .flatten()
                .flat_map(|typed| return typed.types.iter().cloned())
                .collect();
            union_of(dedup(atomics))
        } else {
            None
        };
        return Authenticated { guards, every };
    }
}

fn dedup(atomics: Vec<TAtomic>) -> Vec<TAtomic> {
    let mut kept: Vec<TAtomic> = Vec::with_capacity(atomics.len());
    for atomic in atomics {
        if !kept.contains(&atomic) {
            kept.push(atomic);
        }
    }
    return kept;
}
