use std::collections::BTreeMap;
use std::path::Path;

use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_syntax::cst::{ArrayElement, BinaryOperator, Call, Expression, Literal};

use super::super::evaluate::concat;
use super::super::providers::{
    CONFIG_CACHE, elements, framework_config, optional, parsed, returned,
};
use super::super::values::{Key, Possible, Value, insert, next_index};
use crate::index::IndexError;
use crate::project::{Application, Project};
use crate::syntax::{argument_value, class_or_string};

const ENV: &[u8] = b"env";
const EXTENSION: &str = ".php";
const SEPARATOR: char = '.';
const MERGEABLE: [(&str, &[&str]); 8] = [
    ("auth", &["guards", "providers", "passwords"]),
    ("broadcasting", &["connections"]),
    ("cache", &["stores"]),
    ("database", &["connections"]),
    ("filesystems", &["disks"]),
    ("logging", &["channels"]),
    ("mail", &["mailers"]),
    ("queue", &["connections"]),
];

#[derive(Debug, Clone, Default)]
pub(crate) struct Base {
    cached: Option<Possible>,
    framework: BTreeMap<String, Possible>,
    directory: Option<String>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct Configuration {
    root: Possible,
}

fn evaluated(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> Possible {
    let expression = expression.unparenthesized();
    if let Some(text) = class_or_string(names, expression) {
        return Possible::of(Value::Text(text));
    }
    return match expression {
        Expression::Literal(Literal::Integer(integer)) => integer
            .value
            .and_then(|value| return i64::try_from(value).ok())
            .map_or_else(Possible::unknown, |value| {
                return Possible::of(Value::Int(value));
            }),
        Expression::Literal(Literal::True(_)) => Possible::of(Value::Bool(true)),
        Expression::Literal(Literal::False(_)) => Possible::of(Value::Bool(false)),
        Expression::Literal(Literal::Null(_)) => Possible::of(Value::Null),
        Expression::Array(_) | Expression::LegacyArray(_) => array(names, expression),
        Expression::Binary(binary)
            if matches!(binary.operator, BinaryOperator::StringConcat(_)) =>
        {
            concat(&evaluated(names, binary.lhs), &evaluated(names, binary.rhs))
        }
        Expression::Call(Call::Function(call)) => {
            let environment = matches!(call.function, Expression::Identifier(function) if names.get(function).eq_ignore_ascii_case(ENV));
            let fallback = call.argument_list.arguments.get(1).map(argument_value);
            match (environment, fallback) {
                (true, Some(fallback)) => Possible::unknown().joined(evaluated(names, fallback)),
                _ => Possible::unknown(),
            }
        }
        _ => Possible::unknown(),
    };
}

fn array(names: &ResolvedNames<'_>, expression: &Expression<'_>) -> Possible {
    let Some(elements) = elements(expression) else {
        return Possible::unknown();
    };
    let mut entries: Vec<(Key, Possible)> = Vec::new();
    for element in elements {
        match element {
            ArrayElement::KeyValue(pair) => {
                let key = class_or_string(names, pair.key.unparenthesized()).map_or_else(
                    || {
                        return match pair.key.unparenthesized() {
                            Expression::Literal(Literal::Integer(integer)) => integer
                                .value
                                .and_then(|value| return i64::try_from(value).ok())
                                .map_or(Key::Unknown, Key::Int),
                            _ => Key::Unknown,
                        };
                    },
                    Key::Text,
                );
                insert(&mut entries, key, evaluated(names, pair.value));
            }
            ArrayElement::Value(value) => {
                let index = next_index(&entries);
                insert(&mut entries, Key::Int(index), evaluated(names, value.value));
            }
            ArrayElement::Variadic(_) => insert(&mut entries, Key::Unknown, Possible::unknown()),
            ArrayElement::Missing(_) => {}
        }
    }
    return Possible::of(Value::Array(entries));
}

fn read(file: &File) -> Possible {
    return parsed(file, |program, names| {
        return returned(program)
            .map_or_else(Possible::unknown, |value| return evaluated(names, value));
    });
}

fn merged(base: &Possible, own: &Possible, options: &[&str]) -> Possible {
    let (Some(base), Some(own)) = (single_array(base), single_array(own)) else {
        return own.clone();
    };
    let mut entries = base.to_vec();
    for (key, value) in own {
        let value = match (
            key,
            entries.iter().find(|(present, _)| return present == key),
        ) {
            (Key::Text(name), Some((_, present))) if options.contains(&name.as_str()) => {
                merged(present, value, &[])
            }
            _ => value.clone(),
        };
        match entries
            .iter_mut()
            .find(|(present, _)| return present == key)
        {
            Some((_, slot)) => *slot = value,
            None => entries.push((key.clone(), value)),
        }
    }
    return Possible::of(Value::Array(entries));
}

fn single_array(possible: &Possible) -> Option<&[(Key, Possible)]> {
    let mut values = possible.iter();
    let (Some(Value::Array(entries)), None) = (values.next(), values.next()) else {
        return None;
    };
    return Some(entries);
}

fn namespace(directory: &str, path: &str) -> Option<String> {
    let relative = path.strip_prefix(directory)?.strip_prefix('/')?;
    let stem = relative.strip_suffix(EXTENSION)?;
    return Some(stem.replace('/', &SEPARATOR.to_string()));
}

impl Base {
    pub(crate) fn load(
        project: &Project,
        application: Option<&Application>,
    ) -> Result<Self, IndexError> {
        let Some(application) = application else {
            return Ok(Self::default());
        };
        let directory = application
            .config()
            .strip_prefix(project.root())
            .ok()
            .map(|relative| return relative.to_string_lossy().into_owned());
        let cached = optional(project, &application.bootstrap().join(CONFIG_CACHE))?
            .map(|file| return read(&file));
        let mut framework = BTreeMap::new();
        if cached.is_none()
            && let Some(directory) = framework_config(project)
                .as_deref()
                .and_then(Path::parent)
                .map(Path::to_path_buf)
        {
            let listed = match std::fs::read_dir(&directory) {
                Ok(listed) => listed,
                Err(error) if error.kind() == std::io::ErrorKind::NotFound => {
                    return Ok(Self {
                        cached,
                        framework,
                        directory: None,
                    });
                }
                Err(error) => {
                    return Err(IndexError::Read {
                        path: directory,
                        error,
                    });
                }
            };
            for entry in listed {
                let entry = entry.map_err(|error| {
                    return IndexError::Read {
                        path: directory.clone(),
                        error,
                    };
                })?;
                let path = entry.path();
                let Some(stem) = path
                    .file_name()
                    .and_then(|name| return name.to_str())
                    .and_then(|name| return name.strip_suffix(EXTENSION))
                    .map(str::to_owned)
                else {
                    continue;
                };
                if let Some(file) = optional(project, &path)? {
                    framework.insert(stem, read(&file));
                }
            }
        }
        return Ok(Self {
            cached,
            framework,
            directory,
        });
    }

    pub(crate) fn configuration<'f>(
        &self,
        files: impl Iterator<Item = (&'f str, &'f File)>,
    ) -> Configuration {
        if let Some(cached) = &self.cached {
            return Configuration {
                root: cached.clone(),
            };
        }
        let mut loaded = self.framework.clone();
        if let Some(directory) = &self.directory {
            let mut own: Vec<(String, &File)> = files
                .filter_map(|(path, file)| {
                    return namespace(directory, path).map(|name| return (name, file));
                })
                .collect();
            own.sort_by(|left, right| return left.0.cmp(&right.0));
            for (name, file) in own {
                let value = read(file);
                let options = MERGEABLE
                    .iter()
                    .find(|(mergeable, _)| return *mergeable == name)
                    .map_or(&[][..], |(_, options)| return *options);
                let value = match loaded.get(&name) {
                    Some(base) => merged(base, &value, options),
                    None => value,
                };
                loaded.insert(name, value);
            }
        }
        let entries = loaded
            .into_iter()
            .map(|(name, value)| return (Key::Text(name), value))
            .collect();
        return Configuration {
            root: Possible::of(Value::Array(entries)),
        };
    }
}

pub(crate) fn field(value: &Possible, key: &str) -> Possible {
    let mut current = value.clone();
    for segment in key.split(SEPARATOR) {
        current = current.map(|value| {
            return match value {
                Value::Array(entries) => {
                    let mut found = Possible::default();
                    for (present, value) in entries {
                        match present {
                            Key::Text(name) if name == segment => found.join(value.clone()),
                            Key::Unknown => found.join(value.clone()),
                            Key::Text(_) | Key::Int(_) => {}
                        }
                    }
                    if found.is_empty() {
                        Possible::of(Value::Null)
                    } else {
                        found
                    }
                }
                _ => Possible::unknown(),
            };
        });
    }
    return current;
}

pub(crate) fn entries(value: &Possible) -> Vec<(Key, Possible)> {
    let mut found = Vec::new();
    for entries in value.arrays() {
        for (present, value) in entries {
            insert(&mut found, present.clone(), value.clone());
        }
    }
    return found;
}

impl Configuration {
    pub(crate) fn get(&self, key: &str) -> Possible {
        return field(&self.root, key);
    }
}
