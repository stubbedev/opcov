use super::names::ClassName;
use super::position::ByteSpan;

#[derive(Debug)]
struct Annotation {
    name: Box<[u8]>,
    declared: ClassName,
    statement: ByteSpan,
}

#[derive(Debug, Default)]
pub(super) struct Bindings {
    parameters: Vec<(Box<[u8]>, ClassName)>,
    annotations: Vec<Annotation>,
    writes: Vec<(Box<[u8]>, u32)>,
    opaque: bool,
}

impl Bindings {
    pub(super) fn parameter(&mut self, name: &[u8], declared: ClassName) {
        self.parameters.push((name.into(), declared));
    }

    pub(super) fn annotate(&mut self, name: &[u8], declared: ClassName, statement: ByteSpan) {
        self.annotations.push(Annotation {
            name: name.into(),
            declared,
            statement,
        });
    }

    pub(super) fn write(&mut self, name: &[u8], at: u32) {
        self.writes.push((name.into(), at));
    }

    pub(super) fn writes_of(&self, name: &[u8]) -> Vec<u32> {
        return self
            .writes
            .iter()
            .filter(|(written, _)| return written.as_ref() == name)
            .map(|&(_, offset)| return offset)
            .collect();
    }

    pub(super) const fn make_opaque(&mut self) {
        self.opaque = true;
    }

    pub(super) fn declared(&self, name: &[u8], at: u32) -> Option<&ClassName> {
        if self.opaque {
            return None;
        }
        let mut writes = self
            .writes
            .iter()
            .filter(|(written, _)| return written.as_ref() == name)
            .map(|&(_, offset)| return offset);
        let annotation = self
            .annotations
            .iter()
            .filter(|annotation| {
                return annotation.name.as_ref() == name && annotation.statement.start < at;
            })
            .max_by_key(|annotation| return annotation.statement.start);
        if let Some(annotation) = annotation {
            return writes
                .all(|offset| {
                    return annotation.statement.start <= offset
                        && offset < annotation.statement.end
                        && offset < at;
                })
                .then_some(&annotation.declared);
        }
        if writes.next().is_some() {
            return None;
        }
        return self
            .parameters
            .iter()
            .find(|(parameter, _)| return parameter.as_ref() == name)
            .map(|(_, declared)| return declared);
    }
}
