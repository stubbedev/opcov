use std::collections::BTreeSet;

use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::scalar::TScalar;
use mago_codex::ttype::atomic::scalar::class_like_string::TClassLikeString;
use mago_codex::ttype::atomic::scalar::int::TInteger;
use mago_codex::ttype::union::TUnion;

pub(crate) const ALTERNATIVES: usize = 64;

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct Member {
    pub(crate) class: String,
    pub(crate) method: String,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Callable {
    Method(Member),
    Function(String),
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct Contextual {
    pub(crate) consumers: Vec<String>,
    pub(crate) needs: Option<String>,
    pub(crate) receiver: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Key {
    Int(i64),
    Text(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Value {
    Null,
    Bool(bool),
    Int(i64),
    Text(String),
    Array(Vec<(Key, Possible)>),
    Object(String),
    Dispatcher,
    Closure {
        within: Option<Callable>,
        events: Vec<String>,
    },
    Method(Member),
    Function(String),
    Builder(Contextual),
    Unknown,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct Possible(BTreeSet<Value>);

impl Possible {
    pub(crate) fn of(value: Value) -> Self {
        return Self(BTreeSet::from([value]));
    }

    pub(crate) fn unknown() -> Self {
        return Self::of(Value::Unknown);
    }

    pub(crate) fn text(text: &str) -> Self {
        return Self::of(Value::Text(text.to_owned()));
    }

    pub(crate) fn iter(&self) -> impl Iterator<Item = &Value> {
        return self.0.iter();
    }

    pub(crate) const fn is_empty(&self) -> bool {
        return self.0.is_empty();
    }

    pub(crate) fn contains(&self, value: &Value) -> bool {
        return self.0.contains(value);
    }

    pub(crate) fn join(&mut self, other: Self) {
        self.0.extend(other.0);
        self.bound();
    }

    pub(crate) fn joined(mut self, other: Self) -> Self {
        self.join(other);
        return self;
    }

    pub(crate) fn arrays(&self) -> impl Iterator<Item = &[(Key, Self)]> {
        return self.0.iter().filter_map(|value| {
            return match value {
                Value::Array(entries) => Some(entries.as_slice()),
                _ => None,
            };
        });
    }

    pub(crate) fn map(&self, mut apply: impl FnMut(&Value) -> Self) -> Self {
        let mut mapped = Self::default();
        for value in &self.0 {
            mapped.join(apply(value));
        }
        return mapped;
    }

    fn bound(&mut self) {
        if self.0.len() <= ALTERNATIVES {
            return;
        }
        let mut merged: Vec<(Key, Self)> = Vec::new();
        let mut kept = BTreeSet::new();
        for value in std::mem::take(&mut self.0) {
            match value {
                Value::Array(entries) => {
                    for (key, value) in entries {
                        insert(&mut merged, key, value);
                    }
                }
                other => {
                    kept.insert(other);
                }
            }
        }
        kept.insert(Value::Array(merged));
        if kept.len() > ALTERNATIVES {
            kept.retain(|value| return matches!(value, Value::Array(_)));
            kept.insert(Value::Unknown);
        }
        self.0 = kept;
    }
}

pub(crate) fn insert(entries: &mut Vec<(Key, Possible)>, key: Key, value: Possible) {
    if let Some((_, existing)) = entries
        .iter_mut()
        .find(|(present, _)| return *present == key)
    {
        existing.join(value);
        return;
    }
    entries.push((key, value));
}

pub(crate) fn next_index(entries: &[(Key, Possible)]) -> i64 {
    return entries
        .iter()
        .filter_map(|(key, _)| {
            return match key {
                Key::Int(index) => Some(*index),
                Key::Text(_) | Key::Unknown => None,
            };
        })
        .max()
        .map_or(0, |highest| return highest.saturating_add(1));
}

pub(crate) fn key_of(value: &Value) -> Key {
    return match value {
        Value::Int(index) => Key::Int(*index),
        Value::Text(text) => text
            .parse::<i64>()
            .ok()
            .filter(|index| return index.to_string() == *text)
            .map_or_else(|| return Key::Text(text.clone()), Key::Int),
        Value::Bool(flag) => Key::Int(i64::from(*flag)),
        Value::Null => Key::Text(String::new()),
        Value::Array(_)
        | Value::Object(_)
        | Value::Dispatcher
        | Value::Closure { .. }
        | Value::Method(_)
        | Value::Function(_)
        | Value::Builder(_)
        | Value::Unknown => Key::Unknown,
    };
}

pub(crate) fn key_value(key: &Key) -> Value {
    return match key {
        Key::Int(index) => Value::Int(*index),
        Key::Text(text) => Value::Text(text.clone()),
        Key::Unknown => Value::Unknown,
    };
}

fn literal_key(key: &ArrayKey) -> Key {
    return match key {
        ArrayKey::Integer(index) => Key::Int(*index),
        ArrayKey::String(text) => Key::Text(text.to_string()),
        ArrayKey::ClassLikeConstant { .. } => Key::Unknown,
    };
}

fn keys_of(union: &TUnion) -> Vec<Key> {
    let mut keys = Vec::new();
    for atomic in union.types.iter() {
        let key =
            match atomic {
                TAtomic::Scalar(TScalar::Integer(TInteger::Literal(index))) => Key::Int(*index),
                TAtomic::Scalar(TScalar::ClassLikeString(TClassLikeString::Literal { value })) => {
                    Key::Text(value.to_string())
                }
                TAtomic::Scalar(TScalar::String(string)) => string
                    .get_known_literal_value()
                    .map_or(Key::Unknown, |value| {
                        return Key::Text(String::from_utf8_lossy(value).into_owned());
                    }),
                _ => Key::Unknown,
            };
        if !keys.contains(&key) {
            keys.push(key);
        }
    }
    return keys;
}

fn array_of(array: &TArray) -> Value {
    let mut entries = Vec::new();
    match array {
        TArray::List(list) => {
            for (index, (_, element)) in list
                .known_elements
                .iter()
                .flat_map(|known| return known.iter())
            {
                let index = i64::try_from(*index).unwrap_or(i64::MAX);
                insert(&mut entries, Key::Int(index), of_type(element));
            }
            if !list.element_type.is_never() {
                insert(&mut entries, Key::Unknown, of_type(&list.element_type));
            }
        }
        TArray::Keyed(keyed) => {
            for (key, (_, element)) in keyed
                .known_items
                .iter()
                .flat_map(|known| return known.iter())
            {
                insert(&mut entries, literal_key(key), of_type(element));
            }
            if let Some((keys, values)) = &keyed.parameters {
                let value = of_type(values);
                for key in keys_of(keys) {
                    insert(&mut entries, key, value.clone());
                }
            }
        }
    }
    return Value::Array(entries);
}

pub(crate) fn of_atomic(atomic: &TAtomic) -> Possible {
    let value = match atomic {
        TAtomic::Null | TAtomic::Void => Value::Null,
        TAtomic::Never => return Possible::default(),
        TAtomic::Scalar(TScalar::Bool(boolean)) => {
            return boolean.value.map_or_else(
                || {
                    return Possible::of(Value::Bool(true))
                        .joined(Possible::of(Value::Bool(false)));
                },
                |flag| return Possible::of(Value::Bool(flag)),
            );
        }
        TAtomic::Scalar(TScalar::Integer(TInteger::Literal(number))) => Value::Int(*number),
        TAtomic::Scalar(TScalar::ClassLikeString(TClassLikeString::Literal { value })) => {
            Value::Text(value.to_string())
        }
        TAtomic::Scalar(TScalar::String(string)) => {
            string
                .get_known_literal_value()
                .map_or(Value::Unknown, |value| {
                    return Value::Text(String::from_utf8_lossy(value).into_owned());
                })
        }
        TAtomic::Array(array) => array_of(array),
        TAtomic::Object(TObject::Named(named)) => Value::Object(named.name.to_string()),
        _ => Value::Unknown,
    };
    return Possible::of(value);
}

pub(crate) fn of_type(union: &TUnion) -> Possible {
    let mut possible = Possible::default();
    for atomic in union.types.iter() {
        possible.join(of_atomic(atomic));
    }
    return possible;
}
