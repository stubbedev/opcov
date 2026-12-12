use mago_syntax::cst::Identifier;

const SEPARATOR: u8 = b'\\';

fn unrooted(name: &[u8]) -> &[u8] {
    return name.strip_prefix(&[SEPARATOR]).unwrap_or(name);
}

const fn identifier_bytes<'a>(identifier: &Identifier<'a>) -> &'a [u8] {
    return match identifier {
        Identifier::Local(local) => local.value,
        Identifier::Qualified(qualified) => qualified.value,
        Identifier::FullyQualified(fully) => fully.value,
    };
}

#[derive(Debug, Default)]
pub(super) struct Names {
    namespace: Option<Vec<u8>>,
}

impl Names {
    pub(super) fn enter(&mut self, namespace: Option<&Identifier<'_>>) {
        self.namespace = namespace.map(|name| return unrooted(identifier_bytes(name)).to_vec());
    }

    pub(super) fn leave(&mut self) {
        self.namespace = None;
    }

    pub(super) fn qualify(&self, name: &[u8]) -> Vec<u8> {
        let Some(namespace) = &self.namespace else {
            return name.to_vec();
        };
        return [namespace.as_slice(), &[SEPARATOR], name].concat();
    }
}
