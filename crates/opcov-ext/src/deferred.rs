use std::{ops::Range, rc::Rc};

use opcov_sys::zend_op_array;

use crate::{
    engine::{FileId, UnitId, next_id, slot_of},
    ordinals::Ordinals,
};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct DeferredId(pub(crate) u32);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Progress {
    Waiting,
    Recorded,
    Probed(UnitId),
    Unprobed,
    Destroyed,
}

#[derive(Debug, Clone, Copy)]
struct Deferred {
    op_array: *mut zend_op_array,
    compilation: u32,
    progress: Progress,
}

#[derive(Debug)]
struct Compilation {
    file: FileId,
    functions: Range<u32>,
    ordinals: Rc<Ordinals>,
}

#[derive(Debug, Clone)]
pub(crate) struct Origin {
    pub(crate) op_array: *mut zend_op_array,
    pub(crate) file: FileId,
    pub(crate) ordinals: Rc<Ordinals>,
}

#[derive(Debug, Default)]
pub(crate) struct Deferrals {
    functions: Vec<Deferred>,
    compilations: Vec<Compilation>,
}

impl Deferrals {
    pub(crate) fn begin(&mut self, file: FileId, ordinals: Rc<Ordinals>) -> Option<()> {
        let at = next_id(self.functions.len())?;
        next_id(self.compilations.len())?;
        self.compilations.push(Compilation {
            file,
            functions: at..at,
            ordinals,
        });
        return Some(());
    }

    pub(crate) fn defer(&mut self, op_array: *mut zend_op_array) -> Option<DeferredId> {
        let id = next_id(self.functions.len())?;
        let compilation = next_id(self.compilations.len().checked_sub(1)?)?;
        self.functions.push(Deferred {
            op_array,
            compilation,
            progress: Progress::Waiting,
        });
        self.compilations.last_mut()?.functions.end = id.checked_add(1)?;
        return Some(DeferredId(id));
    }

    pub(crate) fn progress(&self, id: DeferredId) -> Progress {
        return self
            .functions
            .get(slot_of(id.0))
            .map_or(Progress::Destroyed, |deferred| return deferred.progress);
    }

    pub(crate) fn reach(&mut self, id: DeferredId, progress: Progress) {
        if let Some(deferred) = self.functions.get_mut(slot_of(id.0)) {
            deferred.progress = progress;
        }
    }

    pub(crate) fn origin(&self, id: DeferredId) -> Option<Origin> {
        let deferred = self.functions.get(slot_of(id.0))?;
        let compilation = self.compilations.get(slot_of(deferred.compilation))?;
        return Some(Origin {
            op_array: deferred.op_array,
            file: compilation.file,
            ordinals: Rc::clone(&compilation.ordinals),
        });
    }

    pub(crate) fn pending(
        &self,
        file: Option<FileId>,
        wanted: impl Fn(Progress) -> bool,
    ) -> Vec<DeferredId> {
        return self
            .compilations
            .iter()
            .filter(|compilation| return file.is_none_or(|file| return file == compilation.file))
            .flat_map(|compilation| return compilation.functions.clone().map(DeferredId))
            .filter(|&id| return wanted(self.progress(id)))
            .collect();
    }
}
