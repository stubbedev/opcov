use std::cmp::Ordering;
use std::collections::BTreeMap;
use std::fmt;
use std::hash::{Hash, Hasher};

use mago_syntax::cst::{Identifier, UseItem};
use opcov_core::encoding;
use serde::{Serialize, Serializer};

const SEPARATOR: u8 = b'\\';

fn unrooted(name: &[u8]) -> &[u8] {
    return name.strip_prefix(&[SEPARATOR]).unwrap_or(name);
}

fn last_segment(name: &[u8]) -> &[u8] {
    return name
        .rsplit(|&byte| return byte == SEPARATOR)
        .next()
        .unwrap_or(name);
}

#[derive(Debug, Clone)]
pub struct ClassName {
    spelling: Box<[u8]>,
    key: Box<[u8]>,
}

impl ClassName {
    pub(super) fn new(name: &[u8]) -> Self {
        let spelling: Box<[u8]> = unrooted(name).into();
        let key = spelling.to_ascii_lowercase().into_boxed_slice();
        return Self { spelling, key };
    }

    #[must_use]
    pub fn short_key(&self) -> &[u8] {
        return last_segment(&self.key);
    }
}

impl PartialEq for ClassName {
    fn eq(&self, other: &Self) -> bool {
        return self.key == other.key;
    }
}

impl Eq for ClassName {}

impl PartialOrd for ClassName {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        return Some(self.cmp(other));
    }
}

impl Ord for ClassName {
    fn cmp(&self, other: &Self) -> Ordering {
        return self.key.cmp(&other.key);
    }
}

impl Hash for ClassName {
    fn hash<H: Hasher>(&self, state: &mut H) {
        self.key.hash(state);
    }
}

impl fmt::Display for ClassName {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return formatter.write_str(&encoding::encode(&self.spelling));
    }
}

impl Serialize for ClassName {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        return serializer.collect_str(self);
    }
}

pub(super) const fn identifier_bytes<'a>(identifier: &Identifier<'a>) -> &'a [u8] {
    return match identifier {
        Identifier::Local(local) => local.value,
        Identifier::Qualified(qualified) => qualified.value,
        Identifier::FullyQualified(fully) => fully.value,
    };
}

#[derive(Debug, Default)]
pub(super) struct Names {
    namespace: Option<Vec<u8>>,
    classes: BTreeMap<Box<[u8]>, Box<[u8]>>,
}

impl Names {
    pub(super) fn enter(&mut self, namespace: Option<&Identifier<'_>>) {
        self.namespace = namespace.map(|name| return unrooted(identifier_bytes(name)).to_vec());
        self.classes.clear();
    }

    pub(super) fn leave(&mut self) {
        self.namespace = None;
        self.classes.clear();
    }

    pub(super) fn qualify(&self, name: &[u8]) -> Vec<u8> {
        let Some(namespace) = &self.namespace else {
            return name.to_vec();
        };
        return [namespace.as_slice(), &[SEPARATOR], name].concat();
    }

    pub(super) fn import_class(&mut self, prefix: Option<&Identifier<'_>>, item: &UseItem<'_>) {
        let name = unrooted(identifier_bytes(&item.name));
        let target: Box<[u8]> = match prefix {
            Some(prefix) => [unrooted(identifier_bytes(prefix)), &[SEPARATOR], name]
                .concat()
                .into_boxed_slice(),
            None => name.into(),
        };
        let alias = item
            .alias
            .as_ref()
            .map_or_else(|| return last_segment(&target), |alias| return alias.identifier.value);
        self.classes
            .insert(alias.to_ascii_lowercase().into_boxed_slice(), target);
    }

    pub(super) fn class(&self, identifier: &Identifier<'_>) -> ClassName {
        return self.written_class(identifier_bytes(identifier));
    }

    pub(super) fn written_class(&self, name: &[u8]) -> ClassName {
        if name.first() == Some(&SEPARATOR) {
            return ClassName::new(name);
        }
        let (first, rest) = match name.iter().position(|&byte| return byte == SEPARATOR) {
            Some(at) => name.split_at(at),
            None => (name, &[][..]),
        };
        return match self.classes.get(first.to_ascii_lowercase().as_slice()) {
            Some(target) => ClassName::new(&[target.as_ref(), rest].concat()),
            None => ClassName::new(&self.qualify(name)),
        };
    }
}
