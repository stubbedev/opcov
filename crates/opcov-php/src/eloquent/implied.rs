use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::union::TUnion;
use mago_span::Span;

use super::naming::{Naming, On, Slots, factory_relation, naming};
use super::{
    BUILDER, COLLECTION, FACTORY, MODEL, MODEL_TEMPLATE, RELATED_TEMPLATE, RELATION, camel,
    factory_model, folded,
};
use crate::facts::{Magic, Reference, Resolver, flattened_atomics, real_method, serves};
use crate::hierarchy::Scope;
use crate::sites::{Callee, Conversion, Name, Receiver, Usage};
use crate::syntax::{CLOSURE, Slot, short_name};
use crate::types::{
    Classes, Reading, USING_CLASS, USING_PARENT, classes_of, literal_strings, union_of,
};

pub(crate) const UNKNOWN_NAME: &str = "\0eloquent";
pub(crate) const SERIALIZED: &str = "\0serialized";
pub(crate) const INSTANTIATED: &str = "\0instantiated";
const COLUMNS: char = ':';
const NESTED: char = '.';
const ALIAS: &str = "as";
const RELATION_PARAMETERS: [&str; 2] = ["relations", "relation"];
const NAME_PARAMETER: &str = "relationshipname";
const KEY_PARAMETERS: [&str; 2] = ["key", "column"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Use {
    Get,
    Set,
    GetSet,
}

impl Use {
    pub(crate) const fn gets(self) -> bool {
        return matches!(self, Self::Get | Self::GetSet);
    }

    pub(crate) const fn sets(self) -> bool {
        return matches!(self, Self::Set | Self::GetSet);
    }

    pub(crate) const fn meets(self, other: Self) -> bool {
        return self.gets() && other.gets() || self.sets() && other.sets();
    }

    const fn of(usage: Usage) -> Option<Self> {
        return match usage {
            Usage::Read | Usage::Check | Usage::Probe => Some(Self::Get),
            Usage::Write => Some(Self::Set),
            Usage::Update | Usage::Fill => Some(Self::GetSet),
            Usage::Remove => None,
        };
    }

    const fn magics(self) -> &'static [Magic] {
        return match self {
            Self::Get => &[Magic::Get],
            Self::Set => &[Magic::Set],
            Self::GetSet => &[Magic::Get, Magic::Set],
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Key {
    Named(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Path {
    Named(Vec<String>),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Implied {
    Attribute {
        models: Classes,
        key: Key,
        usage: Use,
    },
    Relation {
        models: Classes,
        path: Path,
    },
    Serialized {
        models: Classes,
    },
    Instantiates {
        classes: Classes,
    },
}

impl Implied {
    pub(crate) fn lookup_names(&self) -> Vec<String> {
        return match self {
            Self::Attribute {
                key: Key::Named(key),
                ..
            } => vec![key.to_ascii_lowercase(), folded(key)],
            Self::Relation {
                path: Path::Named(steps),
                ..
            } => steps
                .iter()
                .map(|step| return step.to_ascii_lowercase())
                .collect(),
            Self::Attribute {
                key: Key::Unknown, ..
            }
            | Self::Relation {
                path: Path::Unknown,
                ..
            } => vec![UNKNOWN_NAME.to_owned()],
            Self::Serialized { .. } => vec![SERIALIZED.to_owned()],
            Self::Instantiates { .. } => vec![INSTANTIATED.to_owned()],
        };
    }

    pub(crate) fn for_copy(&self, user: &str, parent: Option<&str>) -> Self {
        return match self {
            Self::Attribute { models, key, usage } => Self::Attribute {
                models: models.for_copy(user, parent),
                key: key.clone(),
                usage: *usage,
            },
            Self::Relation { models, path } => Self::Relation {
                models: models.for_copy(user, parent),
                path: path.clone(),
            },
            Self::Serialized { models } => Self::Serialized {
                models: models.for_copy(user, parent),
            },
            Self::Instantiates { classes } => Self::Instantiates {
                classes: classes.for_copy(user, parent),
            },
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Kind {
    Instances,
    Queries,
    Collections,
    Factories,
}

type Kinds = &'static [Kind];

const INSTANCES: Kinds = &[Kind::Instances];
const LOADED: Kinds = &[Kind::Instances, Kind::Queries, Kind::Collections];
const QUERIED: Kinds = &[Kind::Instances, Kind::Queries];
const BUILT: Kinds = &[Kind::Instances, Kind::Queries, Kind::Factories];
const SERIALIZABLE: Kinds = &[Kind::Instances, Kind::Collections];
const FACTORIES: Kinds = &[Kind::Factories];

fn relation_path(written: &str) -> Path {
    let named = written.split(COLUMNS).next().unwrap_or_default();
    let mut words = named.split_whitespace();
    let relation = match (words.next(), words.next(), words.next(), words.next()) {
        (Some(relation), None, None, None) => relation,
        (Some(relation), Some(alias), Some(_), None) if alias.eq_ignore_ascii_case(ALIAS) => {
            relation
        }
        _ => return Path::Unknown,
    };
    let steps: Vec<String> = relation.split(NESTED).map(str::to_owned).collect();
    if steps.iter().any(String::is_empty) {
        return Path::Unknown;
    }
    return Path::Named(steps);
}

fn closure(atomic: &TAtomic) -> bool {
    return match atomic {
        TAtomic::Callable(_) | TAtomic::Null => true,
        TAtomic::Object(TObject::Named(named)) => named
            .name
            .as_bytes()
            .eq_ignore_ascii_case(CLOSURE.as_bytes()),
        _ => false,
    };
}

fn relation_paths(union: &TUnion, into: &mut Vec<Path>) {
    for atomic in union.types.iter() {
        if let Some(text) = literal_strings(&TUnion::from_atomic(atomic.clone())).first() {
            into.push(relation_path(text));
            continue;
        }
        match atomic {
            TAtomic::Array(TArray::Keyed(keyed)) => {
                if keyed.parameters.is_some() {
                    into.push(Path::Unknown);
                }
                for (key, (_, value)) in keyed
                    .known_items
                    .iter()
                    .flat_map(|known| return known.iter())
                {
                    match key {
                        ArrayKey::String(name) => into.push(relation_path(&name.to_string())),
                        ArrayKey::Integer(_) => relation_paths(value, into),
                        ArrayKey::ClassLikeConstant { .. } => into.push(Path::Unknown),
                    }
                }
            }
            TAtomic::Array(TArray::List(list)) => {
                if !list.element_type.is_never() {
                    relation_paths(&list.element_type, into);
                }
                for (_, value) in list
                    .known_elements
                    .iter()
                    .flat_map(|known| return known.values())
                {
                    relation_paths(value, into);
                }
            }
            other if closure(other) => {}
            _ => into.push(Path::Unknown),
        }
    }
}

fn attribute_keys(union: &TUnion, into: &mut Vec<Key>) {
    for atomic in union.types.iter() {
        match atomic {
            TAtomic::Array(TArray::Keyed(keyed)) => {
                if keyed.parameters.is_some() {
                    into.push(Key::Unknown);
                }
                for key in keyed
                    .known_items
                    .iter()
                    .flat_map(|known| return known.keys())
                {
                    match key {
                        ArrayKey::String(name) => into.push(Key::Named(name.to_string())),
                        ArrayKey::Integer(_) => {}
                        ArrayKey::ClassLikeConstant { .. } => into.push(Key::Unknown),
                    }
                }
            }
            TAtomic::Array(TArray::List(_)) | TAtomic::Null => {}
            _ => into.push(Key::Unknown),
        }
    }
}

fn dedup<T: PartialEq>(found: Vec<T>) -> Vec<T> {
    let mut kept: Vec<T> = Vec::with_capacity(found.len());
    for item in found {
        if !kept.contains(&item) {
            kept.push(item);
        }
    }
    return kept;
}

fn slot_position(slot: &Slot, named: &[&str], position: usize) -> bool {
    return match slot {
        Slot::Position(at) => *at == position,
        Slot::Named(name) => named.iter().any(|wanted| return name == wanted),
    };
}

impl Resolver<'_> {
    fn eloquent_models(&self, union: &TUnion, kinds: Kinds) -> Option<Classes> {
        let receivers = classes_of(union, self.this, Reading::Objects);
        let mut open = receivers.is_open();
        let mut models: Vec<String> = Vec::new();
        let mut eloquent = false;
        if kinds.contains(&Kind::Instances) {
            for class in receivers.known() {
                if class == USING_CLASS || class == USING_PARENT || self.hierarchy.is(class, MODEL)
                {
                    models.push(class.clone());
                    eloquent = true;
                }
            }
        }
        let templated = [
            (BUILDER, MODEL_TEMPLATE, kinds.contains(&Kind::Queries)),
            (RELATION, RELATED_TEMPLATE, kinds.contains(&Kind::Queries)),
            (
                COLLECTION,
                MODEL_TEMPLATE,
                kinds.contains(&Kind::Collections),
            ),
            (FACTORY, MODEL_TEMPLATE, kinds.contains(&Kind::Factories)),
        ];
        for atomic in union.types.iter() {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                continue;
            };
            let name = named.name.to_string();
            for (ancestor, template, wanted) in templated {
                if !wanted || !self.hierarchy.is(&name, ancestor) {
                    continue;
                }
                eloquent = true;
                if ancestor == FACTORY
                    && let Some(model) = factory_model(self.hierarchy.codebase(), &name)
                {
                    models.push(model);
                    continue;
                }
                let Some(bound) =
                    self.template_argument(&name, named.get_type_parameters(), ancestor, template)
                else {
                    open = true;
                    continue;
                };
                let queried = classes_of(&bound, self.this, Reading::Objects);
                let concrete: Vec<String> = queried
                    .known()
                    .iter()
                    .filter(|model| return !model.eq_ignore_ascii_case(MODEL))
                    .cloned()
                    .collect();
                open |= queried.is_open() || concrete.is_empty();
                models.extend(concrete);
            }
        }
        if !eloquent && !open {
            return None;
        }
        models.sort();
        models.dedup();
        return Some(if open {
            Classes::Open(models)
        } else {
            Classes::Known(models)
        });
    }

    fn receiver_models(&self, receiver: &Receiver, kinds: Kinds) -> Option<Classes> {
        return self.receiver_type(receiver).map_or_else(
            || return Some(Classes::unknown()),
            |union| return self.eloquent_models(&union, kinds),
        );
    }

    fn served(&self, models: &Classes, key: &str, usage: Use) -> Classes {
        let unserved: Vec<String> = models
            .known()
            .iter()
            .filter(|model| {
                return !usage.magics().iter().all(|magic| {
                    return serves(self.hierarchy, *magic, model, key, Scope::of(self.this));
                });
            })
            .cloned()
            .collect();
        return models.with(unserved);
    }

    fn named_keys(&self, member: &Name) -> Vec<Key> {
        return match member {
            Name::Literal(member) => vec![Key::Named(member.clone())],
            Name::Dynamic(span) => {
                let names = self.type_of(span).map_or_else(Vec::new, literal_strings);
                if names.is_empty() {
                    vec![Key::Unknown]
                } else {
                    names.into_iter().map(Key::Named).collect()
                }
            }
        };
    }

    pub(crate) fn implied_property(
        &self,
        receiver: &Receiver,
        member: &Name,
        usage: Usage,
    ) -> Vec<Reference> {
        let Some(usage) = Use::of(usage) else {
            return Vec::new();
        };
        let Some(models) = self.receiver_models(receiver, INSTANCES) else {
            return Vec::new();
        };
        return self
            .named_keys(member)
            .into_iter()
            .filter_map(|key| {
                let models = match &key {
                    Key::Named(name) => self.served(&models, name, usage),
                    Key::Unknown => models.clone(),
                };
                if models.known().is_empty() && !models.is_open() {
                    return None;
                }
                return Some(Reference::Eloquent(Implied::Attribute {
                    models,
                    key,
                    usage,
                }));
            })
            .collect();
    }

    pub(crate) fn implied_conversion(
        &self,
        value: &Receiver,
        conversion: Conversion,
    ) -> Vec<Reference> {
        if conversion != Conversion::Json {
            return Vec::new();
        }
        let Some(union) = self.receiver_type(value) else {
            return Vec::new();
        };
        let mut atomics = Vec::new();
        flattened_atomics(&union, &mut atomics);
        let Some(flattened) = union_of(atomics) else {
            return Vec::new();
        };
        return self
            .eloquent_models(&flattened, SERIALIZABLE)
            .into_iter()
            .map(|models| return Reference::Eloquent(Implied::Serialized { models }))
            .collect();
    }

    fn argument_types(
        &self,
        arguments: &[(Slot, Span)],
        named: &[&str],
        positions: impl Fn(usize) -> bool,
    ) -> Vec<Option<&TUnion>> {
        return arguments
            .iter()
            .filter(|(slot, _)| {
                return match slot {
                    Slot::Position(at) => positions(*at),
                    Slot::Named(name) => named.iter().any(|wanted| return name == wanted),
                };
            })
            .map(|(_, span)| return self.type_of(span))
            .collect();
    }

    fn paths_in(&self, arguments: &[(Slot, Span)], slots: Slots) -> Vec<Path> {
        let mut paths = Vec::new();
        let types = self.argument_types(arguments, &RELATION_PARAMETERS, |at| {
            return slots == Slots::Every || at == 0;
        });
        for union in types {
            match union {
                Some(union) => relation_paths(union, &mut paths),
                None => paths.push(Path::Unknown),
            }
        }
        return dedup(paths);
    }

    fn keys_in(&self, arguments: &[(Slot, Span)], positions: impl Fn(usize) -> bool) -> Vec<Key> {
        let mut keys = Vec::new();
        for union in self.argument_types(arguments, &["attributes", "values"], positions) {
            match union {
                Some(union) => attribute_keys(union, &mut keys),
                None => keys.push(Key::Unknown),
            }
        }
        return dedup(keys);
    }

    fn texts_at(
        &self,
        arguments: &[(Slot, Span)],
        named: &[&str],
        position: usize,
    ) -> Option<Vec<Key>> {
        let (_, span) = arguments
            .iter()
            .find(|(slot, _)| return slot_position(slot, named, position))?;
        let literals = self.type_of(span).map_or_else(Vec::new, literal_strings);
        if literals.is_empty() {
            return Some(vec![Key::Unknown]);
        }
        return Some(literals.into_iter().map(Key::Named).collect());
    }

    fn relations(models: &Classes, paths: Vec<Path>) -> Vec<Reference> {
        return paths
            .into_iter()
            .map(|path| {
                return Reference::Eloquent(Implied::Relation {
                    models: models.clone(),
                    path,
                });
            })
            .collect();
    }

    fn morphed(&self, models: &Classes, arguments: &[(Slot, Span)]) -> Vec<Reference> {
        let mut found = Self::relations(models, self.paths_in(arguments, Slots::First));
        let Some(map) = arguments
            .iter()
            .find(|(slot, _)| return slot_position(slot, &["relations"], 1))
            .map(|(_, span)| return self.type_of(span))
        else {
            return found;
        };
        let Some(map) = map else {
            found.push(Reference::Eloquent(Implied::Relation {
                models: Classes::unknown(),
                path: Path::Unknown,
            }));
            return found;
        };
        for atomic in map.types.iter() {
            let TAtomic::Array(TArray::Keyed(keyed)) = atomic else {
                found.push(Reference::Eloquent(Implied::Relation {
                    models: Classes::unknown(),
                    path: Path::Unknown,
                }));
                continue;
            };
            for (key, (_, value)) in keyed
                .known_items
                .iter()
                .flat_map(|known| return known.iter())
            {
                let morphed = match key {
                    ArrayKey::String(class) => Classes::Known(vec![class.to_string()]),
                    _ => Classes::unknown(),
                };
                let mut paths = Vec::new();
                relation_paths(value, &mut paths);
                found.extend(Self::relations(&morphed, dedup(paths)));
            }
        }
        return found;
    }

    fn belonging(
        &self,
        models: &Classes,
        arguments: &[(Slot, Span)],
        derived: bool,
    ) -> Vec<Reference> {
        let names = self
            .texts_at(arguments, &[NAME_PARAMETER], 1)
            .unwrap_or_else(|| {
                if !derived {
                    return vec![Key::Unknown];
                }
                let related = arguments
                    .iter()
                    .find(|(slot, _)| return slot_position(slot, &["related"], 0))
                    .and_then(|(_, span)| return self.type_of(span))
                    .map_or_else(Classes::unknown, |union| {
                        return self
                            .eloquent_models(union, SERIALIZABLE)
                            .unwrap_or_else(Classes::unknown);
                    });
                let mut names: Vec<Key> = related
                    .known()
                    .iter()
                    .map(|class| {
                        return Key::Named(camel(short_name(class)));
                    })
                    .collect();
                if related.is_open() {
                    names.push(Key::Unknown);
                }
                return names;
            });
        return names
            .into_iter()
            .map(|name| {
                return Reference::Eloquent(Implied::Relation {
                    models: models.clone(),
                    path: match name {
                        Key::Named(name) => Path::Named(vec![name]),
                        Key::Unknown => Path::Unknown,
                    },
                });
            })
            .collect();
    }

    fn written(models: &Classes, keys: Vec<Key>, usage: Use) -> Vec<Reference> {
        return keys
            .into_iter()
            .map(|key| {
                return Reference::Eloquent(Implied::Attribute {
                    models: models.clone(),
                    key,
                    usage,
                });
            })
            .collect();
    }

    fn factory_relations(
        &self,
        member: &str,
        receiver: &Receiver,
        arguments: &[(Slot, Span)],
    ) -> Vec<Reference> {
        let Some(models) = self.receiver_models(receiver, FACTORIES) else {
            return Vec::new();
        };
        let Some(relationship) = factory_relation(member) else {
            return Vec::new();
        };
        if !relationship.is_empty() {
            let factories = self
                .receiver_type(receiver)
                .map(|union| return classes_of(&union, self.this, Reading::Objects));
            let real = factories.is_some_and(|factories| {
                return factories.known().iter().any(|factory| {
                    return real_method(self.hierarchy.codebase(), factory, member).is_some();
                });
            });
            if real {
                return Vec::new();
            }
            return Self::relations(&models, vec![Path::Named(vec![camel(relationship)])]);
        }
        let names = self
            .texts_at(arguments, &[NAME_PARAMETER], 1)
            .unwrap_or_else(|| return vec![Key::Unknown]);
        let paths = names
            .into_iter()
            .map(|name| {
                return match name {
                    Key::Named(name) => Path::Named(vec![name]),
                    Key::Unknown => Path::Unknown,
                };
            })
            .collect();
        return Self::relations(&models, paths);
    }

    fn instantiated(&self, arguments: &[(Slot, Span)]) -> Vec<Reference> {
        let classes: Vec<String> = arguments
            .iter()
            .filter_map(|(_, span)| return self.type_of(span))
            .flat_map(literal_strings)
            .filter(|class| return self.hierarchy.is(class, MODEL))
            .collect();
        if classes.is_empty() {
            return Vec::new();
        }
        return vec![Reference::Eloquent(Implied::Instantiates {
            classes: Classes::Known(dedup(classes)),
        })];
    }

    pub(crate) fn implied_call(
        &self,
        callee: &Callee,
        arguments: &[(Slot, Span)],
    ) -> Vec<Reference> {
        let (member, receiver, models) = match callee {
            Callee::New(class) => {
                let classes = self.classes(class);
                let models: Vec<String> = classes
                    .known()
                    .iter()
                    .filter(|class| return self.hierarchy.is(class, MODEL))
                    .cloned()
                    .collect();
                if models.is_empty() {
                    return Vec::new();
                }
                let keys = self.keys_in(arguments, |at| return at == 0);
                return Self::written(&classes.with(models), keys, Use::Set);
            }
            Callee::Function(_)
            | Callee::Method {
                member: Name::Dynamic(_),
                ..
            }
            | Callee::Static {
                member: Name::Dynamic(_),
                ..
            } => return Vec::new(),
            Callee::Method {
                receiver,
                member: Name::Literal(member),
            } => (member.as_str(), Some(receiver), None),
            Callee::Static {
                class,
                member: Name::Literal(member),
                ..
            } => {
                let classes = self.classes(class);
                let models: Vec<String> = classes
                    .known()
                    .iter()
                    .filter(|class| return self.hierarchy.is(class, MODEL))
                    .cloned()
                    .collect();
                if models.is_empty() && !classes.is_open() {
                    return Vec::new();
                }
                (member.as_str(), None, Some(classes.with(models)))
            }
        };
        let mut found = receiver.map_or_else(Vec::new, |receiver| {
            return self.factory_relations(member, receiver, arguments);
        });
        let Some(naming) = naming(member) else {
            return found;
        };
        if naming == Naming::Instantiates {
            found.extend(self.instantiated(arguments));
            return found;
        }
        let instance_only = matches!(
            naming,
            Naming::Writes(On::Instance) | Naming::Key(_) | Naming::Serializes
        );
        if instance_only && receiver.is_none() {
            return found;
        }
        let kinds = match naming {
            Naming::Relations(_) | Naming::Morph => LOADED,
            Naming::BelongsTo | Naming::AttachedTo => QUERIED,
            Naming::Writes(On::Query) => BUILT,
            Naming::Writes(On::Instance) | Naming::Key(_) | Naming::Instantiates => INSTANCES,
            Naming::Serializes => SERIALIZABLE,
        };
        let models = match (receiver, models) {
            (Some(receiver), _) => self.receiver_models(receiver, kinds),
            (None, models) => models,
        };
        let Some(models) = models else {
            return found;
        };
        found.extend(match naming {
            Naming::Relations(slots) => Self::relations(&models, self.paths_in(arguments, slots)),
            Naming::Morph => self.morphed(&models, arguments),
            Naming::BelongsTo => self.belonging(&models, arguments, true),
            Naming::AttachedTo => self.belonging(&models, arguments, false),
            Naming::Writes(_) => {
                Self::written(&models, self.keys_in(arguments, |_| return true), Use::Set)
            }
            Naming::Key(usage) => Self::written(
                &models,
                self.texts_at(arguments, &KEY_PARAMETERS, 0)
                    .unwrap_or_default(),
                usage,
            ),
            Naming::Serializes => vec![Reference::Eloquent(Implied::Serialized { models })],
            Naming::Instantiates => Vec::new(),
        });
        return found;
    }
}
