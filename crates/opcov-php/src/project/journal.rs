use std::collections::BTreeSet;
use std::fmt;
use std::io;
use std::path::{Path, PathBuf};
use std::sync::{Mutex, PoisonError};

use crate::cache::{Digest, digest};

pub(super) enum Observed<'a> {
    Read(Result<&'a [u8], io::ErrorKind>),
    File(bool),
    Directory(bool),
    Listing(Result<&'a [PathBuf], io::ErrorKind>),
    Locked,
}

#[derive(Default)]
pub(super) struct Journal(Mutex<BTreeSet<Digest>>);

impl fmt::Debug for Journal {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return formatter
            .debug_tuple("Journal")
            .field(&self.locked().len())
            .finish();
    }
}

pub(super) fn update_bytes(hasher: &mut blake3::Hasher, bytes: &[u8]) {
    hasher.update(&bytes.len().to_le_bytes());
    hasher.update(bytes);
}

pub(super) fn update_path(hasher: &mut blake3::Hasher, path: &Path) {
    update_bytes(hasher, path.as_os_str().as_encoded_bytes());
}

pub(super) fn update_paths(hasher: &mut blake3::Hasher, paths: &[PathBuf]) {
    hasher.update(&paths.len().to_le_bytes());
    for path in paths {
        update_path(hasher, path);
    }
}

pub(super) fn update_optional(hasher: &mut blake3::Hasher, bytes: Option<&[u8]>) {
    match bytes {
        Some(bytes) => {
            hasher.update(&[1]);
            update_bytes(hasher, bytes);
        }
        None => {
            hasher.update(&[0]);
        }
    }
}

fn update_error(hasher: &mut blake3::Hasher, kind: io::ErrorKind) {
    hasher.update(&[1]);
    update_bytes(hasher, format!("{kind:?}").as_bytes());
}

fn observation(path: &Path, observed: &Observed<'_>) -> Digest {
    let mut hasher = blake3::Hasher::new();
    update_path(&mut hasher, path);
    match observed {
        Observed::Read(Ok(contents)) => {
            hasher.update(&[0, 0]);
            hasher.update(&digest(contents));
        }
        Observed::Read(Err(kind)) => {
            hasher.update(&[0]);
            update_error(&mut hasher, *kind);
        }
        Observed::File(exists) => {
            hasher.update(&[1, u8::from(*exists)]);
        }
        Observed::Directory(exists) => {
            hasher.update(&[2, u8::from(*exists)]);
        }
        Observed::Listing(Ok(entries)) => {
            hasher.update(&[3, 0]);
            update_paths(&mut hasher, entries);
        }
        Observed::Listing(Err(kind)) => {
            hasher.update(&[3]);
            update_error(&mut hasher, *kind);
        }
        Observed::Locked => {
            hasher.update(&[4]);
        }
    }
    return *hasher.finalize().as_bytes();
}

impl Journal {
    fn locked(&self) -> std::sync::MutexGuard<'_, BTreeSet<Digest>> {
        return self.0.lock().unwrap_or_else(PoisonError::into_inner);
    }

    pub(super) fn note(&self, path: &Path, observed: &Observed<'_>) {
        let observation = observation(path, observed);
        self.locked().insert(observation);
    }

    pub(super) fn update(&self, hasher: &mut blake3::Hasher) {
        let observations = self.locked();
        hasher.update(&observations.len().to_le_bytes());
        for observation in observations.iter() {
            hasher.update(observation);
        }
    }
}
