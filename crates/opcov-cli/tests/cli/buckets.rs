use std::fs;
use std::path::{Path, PathBuf};
use std::process::Output;

use serde_json::{Value, json};

use super::fixture::{SOURCE, fixture_source, run, sha256, stderr, stdout, unified, workspace};

const BAR: &str = "app/Bar.php";
const BAR_SOURCE: &str = "<?php\n\nnamespace App;\n\nfunction bar(): int\n{\n    return 1;\n}\n";
const PROVIDERS: &str = "data providers of T\\A";

fn document(root: &Path, tests: &Value, files: &Value) -> String {
    return json!({
        "schema": "opcov-report/2",
        "generator": {"opcov": "1.0.0", "php": "8.5.12", "zts": false, "vm": "HYBRID"},
        "settings": {"collect_paths": ["app"], "exclude_paths": [], "exclude_pattern": null},
        "paths": {"mode": "relative", "root": root.to_str().unwrap()},
        "tests": tests,
        "files": files,
    })
    .to_string();
}

fn entry(source: &str, lines: &Value, functions: &Value) -> Value {
    return json!({"sha256": sha256(source.as_bytes()), "lines": lines, "functions": functions});
}

fn outcome(id: u32, site: u32, kind: &str, line: u32, hits: &Value) -> Value {
    return json!({"id": format!("o{id}"), "site": site, "kind": kind, "line": line, "span": null, "hits": hits});
}

fn bar_function(bucket_only: &Value) -> Value {
    let test = json!([0]);
    return json!({
        "App\\Foo::bar": {
            "span": null,
            "outcomes": [
                outcome(1, 2, "CoalesceValue", 9, &test),
                outcome(2, 2, "CoalesceFallback", 9, &test),
                outcome(3, 4, "IfTrue", 10, &test),
                outcome(4, 4, "IfFalse", 10, &test),
                outcome(5, 7, "LoopBack", 13, &test),
                outcome(6, 7, "LoopExit", 13, bucket_only),
            ],
            "loops": [{"id": "l1", "site": 7, "kind": "Foreach", "line": 13, "zero": bucket_only, "second": bucket_only}]
        }
    });
}

fn gate(name: &str, format: &str) -> Output {
    let directory = workspace(name);
    let source = fs::read_to_string(fixture_source()).unwrap();
    fs::write(directory.join(SOURCE), &source).unwrap();
    let report = directory.join("report.json");
    let lines = json!({"9": [0], "10": [0], "11": [0], "13": [0], "14": [1], "16": [0]});
    let files = json!({SOURCE: entry(&source, &lines, &bar_function(&json!([1])))});
    let tests = json!(["T\\A::one", {"bucket": "providers", "class": "T\\A"}]);
    fs::write(&report, document(&directory, &tests, &files)).unwrap();
    return run(&[
        "gate",
        "--report",
        report.to_str().unwrap(),
        "--base",
        directory.to_str().unwrap(),
        "--files",
        "app/Foo.php:14",
        "--format",
        format,
    ]);
}

#[test]
fn what_ran_only_outside_tests_counts_toward_the_gate_and_is_listed() {
    let output = gate("buckets_gate_json", "json");
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result: Value = serde_json::from_str(&stdout(&output)).unwrap();
    let bar = &result["files"][0]["functions"][0];
    assert_eq!(bar["key"], "App\\Foo::bar", "{result}");
    assert_eq!(
        bar["outcomes_outside_tests"],
        json!([{"id": "o6", "kind": "LoopExit", "line": 13, "span": null, "outside": [PROVIDERS]}]),
        "the outcome only a bucket took is named"
    );
    assert_eq!(
        bar["loops_outside_tests"],
        json!([
            {"id": "l1", "kind": "Foreach", "line": 13, "ran": "zero", "outside": [PROVIDERS]},
            {"id": "l1", "kind": "Foreach", "line": 13, "ran": "twice", "outside": [PROVIDERS]}
        ]),
        "so are the loop findings"
    );
    let line = bar["lines"]
        .as_array()
        .unwrap()
        .iter()
        .find(|line| return line["line"] == 14)
        .unwrap();
    assert_eq!(
        *line,
        json!({"line": 14, "tests": [], "outside": [PROVIDERS]}),
        "the line lists the bucket apart from the tests"
    );
}

#[test]
fn the_text_gate_says_what_ran_only_outside_tests() {
    let output = gate("buckets_gate_text", "text");
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let text = stdout(&output);
    assert!(
        text.contains(&format!(
            "    outcome o6 LoopExit at line 13 was taken only outside tests: {PROVIDERS}\n"
        )),
        "{text}"
    );
    assert!(
        text.contains(&format!(
            "    loop l1 (Foreach, line 13) ran zero times only outside tests: {PROVIDERS}\n"
        )),
        "{text}"
    );
    assert!(
        text.contains(&format!("    line 14: outside tests: {PROVIDERS}\n")),
        "{text}"
    );
    assert!(text.contains("    line 9: T\\A::one\n"), "{text}");
}

struct Project {
    directory: PathBuf,
    baseline: PathBuf,
    diff: PathBuf,
    new: String,
}

fn project(name: &str, tests: &Value, foo_lines: &Value, bar_lines: &Value) -> Project {
    let directory = workspace(name);
    let base = fs::read_to_string(fixture_source()).unwrap();
    let new = base.replacen("return $x * 2;", "return $x * 3;", 1);
    fs::write(directory.join(SOURCE), &new).unwrap();
    fs::write(directory.join(BAR), BAR_SOURCE).unwrap();
    let baseline = directory.join("baseline.json");
    let files = json!({
        BAR: entry(BAR_SOURCE, bar_lines, &json!({})),
        SOURCE: entry(&base, foo_lines, &json!({})),
    });
    fs::write(&baseline, document(&directory, tests, &files)).unwrap();
    let diff = directory.join("change.diff");
    fs::write(&diff, unified(SOURCE, Some(&base), Some(&new))).unwrap();
    return Project {
        directory,
        baseline,
        diff,
        new,
    };
}

impl Project {
    fn impact(&self, extra: &[&str]) -> Output {
        let mut arguments = vec![
            "impact",
            "--report",
            self.baseline.to_str().unwrap(),
            "--diff",
            self.diff.to_str().unwrap(),
            "--base",
            self.directory.to_str().unwrap(),
        ];
        arguments.extend_from_slice(extra);
        return run(&arguments);
    }

    fn stitch(&self, tests: &Value, files: &Value) -> (Output, PathBuf) {
        let partial = self.directory.join("partial.json");
        fs::write(&partial, document(&self.directory, tests, files)).unwrap();
        let output = self.directory.join("stitched.json");
        let result = run(&[
            "stitch",
            "--baseline",
            self.baseline.to_str().unwrap(),
            "--partial",
            partial.to_str().unwrap(),
            "--diff",
            self.diff.to_str().unwrap(),
            "--base",
            self.directory.to_str().unwrap(),
            "-o",
            output.to_str().unwrap(),
        ]);
        return (result, output);
    }
}

#[test]
fn a_function_a_class_setup_ran_selects_its_test_class() {
    let tests = json!(["T\\A::one", "T\\B::two", {"bucket": "class_setup", "class": "T\\C"}]);
    let project = project(
        "buckets_impact_class",
        &tests,
        &json!({"9": [0, 1], "21": [2]}),
        &json!({}),
    );
    let output = project.impact(&["--format", "json"]);
    assert_eq!(output.status.code(), Some(0), "{}", stderr(&output));
    let result: Value = serde_json::from_slice(&output.stdout).unwrap();
    assert_eq!(result["tests"], json!([]), "no test entered baz");
    assert_eq!(
        result["classes"],
        json!(["T\\C"]),
        "the class whose setup ran it"
    );
    assert_eq!(
        result["changes"][0]["functions"][0]["outside"],
        json!([{"bucket": "class_setup", "class": "T\\C"}]),
        "{result}"
    );
    let filter = project.impact(&["--format", "filter"]);
    assert_eq!(filter.status.code(), Some(0), "{}", stderr(&filter));
    assert_eq!(
        stdout(&filter),
        "/^(?:T\\\\C::)/i\n",
        "the whole class reruns"
    );
}

#[test]
fn a_function_the_bootstrap_ran_cannot_be_bounded() {
    let tests = json!(["T\\A::one", {"bucket": "bootstrap"}]);
    let project = project(
        "buckets_impact_bootstrap",
        &tests,
        &json!({"9": [0], "21": [1]}),
        &json!({}),
    );
    let output = project.impact(&[]);
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    assert!(
        stdout(&output).contains(
            "  run every test: App\\Foo::baz ran while the test runner bootstrapped, so every test may depend on it\n"
        ),
        "{}",
        stdout(&output)
    );
}

#[test]
fn a_function_that_ran_only_between_tests_cannot_be_bounded() {
    let tests = json!(["T\\A::one", {"bucket": "between_tests"}]);
    let project = project(
        "buckets_impact_between_tests",
        &tests,
        &json!({"9": [0], "21": [1]}),
        &json!({}),
    );
    let output = project.impact(&[]);
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    assert!(
        stdout(&output).contains(
            "  run every test: App\\Foo::baz ran between tests, outside every test and bucket, so the test it depends on is unknown\n"
        ),
        "{}",
        stdout(&output)
    );
}

#[test]
fn stitching_keeps_the_buckets_of_classes_that_did_not_rerun() {
    let tests = json!([
        "T\\A::one",
        "T\\B::two",
        "T\\C::three",
        {"bucket": "bootstrap"},
        {"bucket": "class_setup", "class": "T\\B"},
        {"bucket": "class_setup", "class": "T\\C"}
    ]);
    let project = project(
        "buckets_stitch",
        &tests,
        &json!({"9": [0, 1], "21": [1]}),
        &json!({"7": [0, 3, 4, 5]}),
    );
    let (output, stitched) = project.stitch(
        &json!(["T\\A::one", "T\\B::two", {"bucket": "bootstrap"}]),
        &json!({
            BAR: entry(BAR_SOURCE, &json!({"7": [0, 2]}), &json!({})),
            SOURCE: entry(&project.new, &json!({"9": [0, 1], "21": [1]}), &json!({})),
        }),
    );
    assert_eq!(output.status.code(), Some(0), "{}", stderr(&output));
    let report: Value = serde_json::from_slice(&fs::read(stitched).unwrap()).unwrap();
    assert_eq!(
        report["tests"],
        json!([
            "T\\A::one",
            "T\\B::two",
            "T\\C::three",
            {"bucket": "bootstrap"},
            {"bucket": "class_setup", "class": "T\\C"}
        ]),
        "the rerun's bootstrap replaces the baseline's, a rerun class's setup leaves with it"
    );
    assert_eq!(
        report["files"][BAR]["lines"],
        json!({"7": [0, 3, 4]}),
        "the setup of a class that did not rerun keeps its hits"
    );
}
