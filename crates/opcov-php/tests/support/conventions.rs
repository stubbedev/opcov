#![expect(
    clippy::redundant_pub_crate,
    reason = "pub(crate) is the intended visibility; the pub this lint suggests is denied by rustc unreachable_pub"
)]

use std::fs;
use std::path::{Path, PathBuf};

use crate::fixture::fixture_copy;

pub(crate) fn overlay(from: &Path, to: &Path) {
    for entry in fs::read_dir(from).unwrap() {
        let entry = entry.unwrap();
        let target = to.join(entry.file_name());
        if entry.file_type().unwrap().is_dir() {
            fs::create_dir_all(&target).unwrap();
            overlay(&entry.path(), &target);
        } else {
            fs::copy(entry.path(), target).unwrap();
        }
    }
}

pub(crate) fn conventions_copy(name: &str, files: &[(&str, &str)]) -> PathBuf {
    let root = fixture_copy("project", name);
    overlay(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/conventions"),
        &root,
    );
    for (path, source) in files {
        let path = root.join(path);
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(path, source).unwrap();
    }
    return root;
}
