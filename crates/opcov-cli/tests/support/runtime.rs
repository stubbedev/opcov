#![expect(
    clippy::redundant_pub_crate,
    reason = "pub(crate) is the intended visibility; the pub this lint suggests is denied by rustc unreachable_pub"
)]

use std::fs;
use std::path::PathBuf;

pub(crate) fn runtime_directory(name: &str) -> PathBuf {
    let runtime = std::env::temp_dir().join(format!("opcov-{name}-{}", std::process::id()));
    if runtime.exists() {
        fs::remove_dir_all(&runtime).unwrap();
    }
    fs::create_dir_all(&runtime).unwrap();
    return runtime;
}
