#[cfg(test)]
#[path = "support/runtime.rs"]
mod runtime;

#[cfg(test)]
mod consumers_tests {
    use std::fs;
    use std::path::{Path, PathBuf};
    use std::process::{Child, Command, Output, Stdio};
    use std::time::{Duration, Instant};

    use super::runtime::runtime_directory;

    const BINARY: &str = env!("CARGO_BIN_EXE_opcov");
    const STARTUP: Duration = Duration::from_mins(2);
    const POLL: Duration = Duration::from_millis(50);
    const TARGET: &str = "method App\\Services\\Ledger::record";
    const TEST: &str = "tests/Unit/LedgerTest.php";
    const TEST_SOURCE: &str = "<?php

namespace Tests\\Unit;

use App\\Services\\Ledger;
use Tests\\TestCase;

class LedgerTest extends TestCase
{
    public function test_records_an_entry(): void
    {
        (new Ledger())->record('opening');
    }
}
";

    struct Server(Child);

    impl Drop for Server {
        fn drop(&mut self) {
            if matches!(self.0.try_wait(), Ok(None)) && self.0.kill().is_ok() {
                assert!(self.0.wait().is_ok(), "opcov serve is reaped");
            }
        }
    }

    fn copy(from: &Path, to: &Path) {
        fs::create_dir_all(to).unwrap();
        for entry in fs::read_dir(from).unwrap() {
            let entry = entry.unwrap();
            let target = to.join(entry.file_name());
            if entry.file_type().unwrap().is_dir() {
                copy(&entry.path(), &target);
            } else {
                fs::copy(entry.path(), target).unwrap();
            }
        }
    }

    fn workspace(name: &str) -> (PathBuf, PathBuf) {
        let base = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("consumers-tests-{name}"));
        if base.exists() {
            fs::remove_dir_all(&base).unwrap();
        }
        let root = base.join("project");
        copy(
            &Path::new(env!("CARGO_MANIFEST_DIR"))
                .join("../opcov-php/tests/fixtures/testing_edges"),
            &root,
        );
        fs::write(root.join(TEST), TEST_SOURCE).unwrap();
        return (root, runtime_directory(&format!("consumers-tests-{name}")));
    }

    fn consumers(runtime: &Path, root: &Path, extra: &[&str]) -> serde_json::Value {
        let mut arguments = vec![
            "consumers",
            "--root",
            root.to_str().unwrap(),
            "--target",
            TARGET,
            "--format",
            "json",
        ];
        arguments.extend_from_slice(extra);
        let output: Output = Command::new(BINARY)
            .env("XDG_RUNTIME_DIR", runtime)
            .args(&arguments)
            .output()
            .unwrap();
        assert!(
            output.status.success(),
            "{}",
            String::from_utf8_lossy(&output.stderr)
        );
        return serde_json::from_slice(&output.stdout).unwrap();
    }

    fn start(runtime: &Path, root: &Path) -> Server {
        let mut server = Command::new(BINARY)
            .env("XDG_RUNTIME_DIR", runtime)
            .args(["serve", "--root", root.to_str().unwrap()])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .unwrap();
        let started = Instant::now();
        while fs::read_dir(runtime).unwrap().next().is_none() {
            assert!(started.elapsed() < STARTUP, "opcov serve did not listen");
            if let Some(status) = server.try_wait().unwrap() {
                panic!("opcov serve exited before it listened: {status}");
            }
            std::thread::sleep(POLL);
        }
        return Server(server);
    }

    fn without_origin(mut value: serde_json::Value) -> serde_json::Value {
        let object = value.as_object_mut().unwrap();
        object.remove("served");
        object.remove("analysed");
        return value;
    }

    fn paths(answer: &serde_json::Value) -> Vec<String> {
        return answer["consumers"]
            .as_array()
            .unwrap()
            .iter()
            .map(|consumer| return consumer["path"].as_str().unwrap().to_owned())
            .collect();
    }

    #[test]
    fn tests_index_the_autoload_dev_sources_served_and_in_process_alike() {
        let (root, runtime) = workspace("served");
        let alone = consumers(&runtime, &root, &["--tests", "--no-serve"]);
        assert_eq!(alone["served"], false, "no server runs yet");
        assert!(
            paths(&alone).iter().any(|path| return path == TEST),
            "--tests searches the autoload-dev sources: {alone}"
        );
        let production = consumers(&runtime, &root, &["--no-serve"]);
        assert!(
            paths(&production)
                .iter()
                .all(|path| return !path.starts_with("tests/")),
            "without --tests the autoload-dev sources are not searched: {production}"
        );
        let _server = start(&runtime, &root);
        let served = consumers(&runtime, &root, &["--tests"]);
        assert_eq!(served["served"], true, "the server answers --tests");
        assert_eq!(
            without_origin(served),
            without_origin(alone),
            "the server answers --tests exactly as a search in process"
        );
        let served_production = consumers(&runtime, &root, &[]);
        assert_eq!(served_production["served"], true, "the server answers");
        assert_eq!(
            without_origin(served_production),
            without_origin(production),
            "a --tests query leaves the server's answers without --tests unchanged"
        );
    }
}
