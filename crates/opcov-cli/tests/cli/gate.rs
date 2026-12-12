use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

use serde_json::Value;

use super::fixture::{BINARY, Extras, project, report_of, run, sha256, stderr, stdout, workspace};
use super::runtime::runtime_directory;

fn gate(directory: &Path, report: &Path, arguments: &[&str]) -> std::process::Output {
    let mut all = vec![
        "gate",
        "--report",
        report.to_str().unwrap(),
        "--base",
        directory.to_str().unwrap(),
    ];
    all.extend_from_slice(arguments);
    return run(&all);
}

fn json(output: &std::process::Output) -> Value {
    return serde_json::from_str(&stdout(output)).unwrap();
}

fn function_keys(result: &Value) -> Vec<String> {
    return result["files"]
        .as_array()
        .unwrap()
        .iter()
        .flat_map(|file| return file["functions"].as_array().unwrap().iter())
        .map(|function| return function["key"].as_str().unwrap().to_owned())
        .collect();
}

fn function<'v>(result: &'v Value, key: &str) -> &'v Value {
    return result["files"][0]["functions"]
        .as_array()
        .unwrap()
        .iter()
        .find(|function| return function["key"] == key)
        .unwrap();
}

#[test]
fn reports_uncovered_lines_of_a_changed_function() {
    let (directory, report) = project("gate_uncovered", Extras::default());
    let output = gate(&directory, &report, &["--files", "app/Foo.php:21"]);
    assert_eq!(
        output.status.code(),
        Some(1),
        "uncovered lines are findings"
    );
    let text = stdout(&output);
    assert!(text.contains("  App\\Foo::baz (lines 19-22)\n"), "{text}");
    assert!(text.contains("    uncovered lines: 21\n"), "{text}");
    assert!(
        text.contains("gate: 1 finding(s) in 1 changed function(s)"),
        "{text}"
    );
}

#[test]
fn reports_unseen_outcomes_and_loop_findings_with_the_tests_per_line() {
    let (directory, report) = project("gate_outcomes", Extras::default());
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Foo.php:14", "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(1),
        "unseen outcomes are findings"
    );
    let result = json(&output);
    assert_eq!(result["verdict"], "findings", "verdict");
    assert_eq!(
        function_keys(&result),
        ["App\\Foo::bar"],
        "only bar changed"
    );
    let bar = function(&result, "App\\Foo::bar");
    assert_eq!(
        bar["span"],
        serde_json::json!([7, 5, 17, 6]),
        "span from the source"
    );
    assert_eq!(
        bar["uncovered_lines"],
        serde_json::json!([]),
        "every line ran"
    );
    assert_eq!(
        bar["unseen_outcomes"],
        serde_json::json!([{"id": "o6", "kind": "LoopExit", "line": 13, "span": null}]),
        "the engine outcome o7 does not count toward verdicts"
    );
    let looped = serde_json::json!([{"id": "l1", "kind": "Foreach", "line": 13}]);
    assert_eq!(
        bar["loops_never_zero"], looped,
        "the loop never ran zero times"
    );
    assert_eq!(bar["loops_never_twice"], looped, "the loop never ran twice");
    assert_eq!(
        bar["lines"][0],
        serde_json::json!({"line": 9, "tests": ["T\\A::one", "T\\B::two"]}),
        "each line lists the tests that ran it"
    );
    assert_eq!(result["findings"], 3, "three findings");
}

#[test]
fn passes_a_covered_function_and_checks_its_closures() {
    let (directory, report) = project("gate_pass", Extras::default());
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Foo.php:28", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result = json(&output);
    assert_eq!(result["verdict"], "pass", "verdict");
    assert_eq!(
        function_keys(&result),
        ["App\\helper", "{closure}@app/Foo.php:27-27"],
        "the arrow function inside the changed function is checked too"
    );
}

#[test]
fn a_change_inside_a_closure_checks_only_the_closure() {
    let (directory, report) = project("gate_closure", Extras::default());
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Foo.php:27", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    assert_eq!(
        function_keys(&json(&output)),
        ["{closure}@app/Foo.php:27-27"],
        "the innermost function owns the line"
    );
}

#[test]
fn a_bare_path_checks_every_function_of_the_file() {
    let (directory, report) = project("gate_whole", Extras::default());
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Foo.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "baz and bar have findings");
    assert_eq!(
        function_keys(&json(&output)),
        [
            "{main}@app/Foo.php",
            "App\\Foo::bar",
            "App\\Foo::baz",
            "App\\helper",
            "{closure}@app/Foo.php:27-27"
        ],
        "every function, in source order"
    );
}

fn edit_report(report: &Path, from: &str, to: &str) {
    let text = fs::read_to_string(report).unwrap();
    assert!(text.contains(from), "the report holds {from}");
    fs::write(report, text.replacen(from, to, 1)).unwrap();
}

fn write_source(directory: &Path, relative: &str) {
    let path = directory.join(relative);
    fs::create_dir_all(path.parent().unwrap()).unwrap();
    fs::write(
        path,
        "<?php\n\nfunction fresh(): int\n{\n    return 1;\n}\n",
    )
    .unwrap();
}

#[test]
fn a_changed_file_no_test_loaded_is_a_finding() {
    let (directory, report) = project("gate_unloaded", Extras::default());
    write_source(&directory, "app/New.php");
    let output = gate(&directory, &report, &["--files", "app/New.php:3-5,1"]);
    assert_eq!(
        output.status.code(),
        Some(1),
        "a selected file that no test loaded fails the gate"
    );
    let text = stdout(&output);
    assert!(
        text.contains("app/New.php\n  never loaded by any test: changed lines 1, 3-5\n"),
        "{text}"
    );
    assert!(
        text.contains(
            "gate: 1 finding(s) in 0 changed function(s) and 1 changed file(s) no test loaded\n"
        ),
        "{text}"
    );
    let output = gate(
        &directory,
        &report,
        &[
            "--files",
            "app/New.php",
            "app/Foo.php:28",
            "--format",
            "json",
        ],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    let result = json(&output);
    assert_eq!(result["verdict"], "findings", "verdict");
    assert_eq!(result["findings"], 1, "one finding per unloaded file");
    assert_eq!(
        result["unloaded"],
        serde_json::json!([{"path": "app/New.php", "changed": "whole_file"}]),
        "a bare path changes the whole file"
    );
    assert_eq!(
        function_keys(&result),
        ["App\\helper", "{closure}@app/Foo.php:27-27"],
        "loaded files are still checked per function"
    );
    assert_eq!(result["unmeasured"], serde_json::json!([]), "unmeasured");
}

#[test]
fn a_diff_of_a_file_no_test_loaded_lists_its_changed_and_removed_lines() {
    let (directory, report) = project("gate_unloaded_diff", Extras::default());
    write_source(&directory, "app/New.php");
    let patch = directory.join("change.diff");
    fs::write(
        &patch,
        "--- a/app/New.php\n+++ b/app/New.php\n@@ -5 +5 @@\n-    return 2;\n+    return 1;\n@@ -7,2 +6,0 @@\n-\n-function gone() {}\n",
    )
    .unwrap();
    let output = gate(
        &directory,
        &report,
        &["--diff", patch.to_str().unwrap(), "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    assert_eq!(
        json(&output)["unloaded"],
        serde_json::json!([{
            "path": "app/New.php",
            "changed": {"parts": {"lines": [5], "removed_before": [7]}}
        }]),
        "changed lines and the gaps of removed lines"
    );
}

#[test]
fn lists_changed_files_that_cannot_be_measured_without_failing() {
    let (directory, report) = project("gate_unmeasured", Extras::default());
    write_source(&directory, "tests/FooTest.php");
    write_source(&directory, "app/Generated/Proxy.php");
    edit_report(
        &report,
        r#""exclude_paths":[]"#,
        r#""exclude_paths":["app/Generated"]"#,
    );
    let output = gate(
        &directory,
        &report,
        &[
            "--files",
            "README.md",
            "../outside.php",
            "app/Gone.php",
            "tests/FooTest.php",
            "app/Generated/Proxy.php",
        ],
    );
    assert_eq!(
        output.status.code(),
        Some(0),
        "unmeasurable files are not findings"
    );
    let text = stdout(&output);
    for line in [
        "not in the report: README.md (not a .php file)\n",
        "not in the report: ../outside.php (outside the report's root)\n",
        "not in the report: app/Gone.php (does not exist)\n",
        "not in the report: tests/FooTest.php (not in opcov.collect_paths)\n",
        "not in the report: app/Generated/Proxy.php (excluded by opcov.exclude_paths entry ",
        "gate: pass, 0 changed function(s) checked",
    ] {
        assert!(text.contains(line), "{line:?} in {text}");
    }
}

#[test]
fn does_not_guess_what_an_exclude_pattern_selects() {
    let (directory, report) = project("gate_pattern", Extras::default());
    write_source(&directory, "app/New.php");
    edit_report(
        &report,
        r#""exclude_pattern":null"#,
        r#""exclude_pattern":"~/New~""#,
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/New.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result = json(&output);
    assert_eq!(result["unloaded"], serde_json::json!([]), "no finding");
    assert_eq!(
        result["unmeasured"],
        serde_json::json!([{
            "path": "app/New.php",
            "reason": "the report's opcov.exclude_pattern may exclude it, and the gate cannot evaluate PCRE patterns"
        }]),
        "the pattern is named as the reason"
    );
}

#[test]
fn refuses_a_collect_path_that_no_longer_resolves() {
    let (directory, report) = project("gate_collect_missing", Extras::default());
    write_source(&directory, "app/New.php");
    edit_report(
        &report,
        r#""collect_paths":["app"]"#,
        r#""collect_paths":["src"]"#,
    );
    let output = gate(&directory, &report, &["--files", "app/New.php"]);
    assert_eq!(
        output.status.code(),
        Some(2),
        "the selection cannot be rebuilt"
    );
    let message = stderr(&output);
    assert!(
        message.contains("cannot rebuild the report's file selection relative to"),
        "{message}"
    );
    assert!(message.contains("src"), "{message}");
}

#[test]
fn reads_entries_from_list_files_and_standard_input() {
    let (directory, report) = project("gate_lists", Extras::default());
    let list = directory.join("changed.txt");
    fs::write(&list, "app/Foo.php:21\n\nREADME.md\n").unwrap();
    let mut child = Command::new(BINARY)
        .args([
            "gate",
            "--report",
            report.to_str().unwrap(),
            "--base",
            directory.to_str().unwrap(),
            "--format",
            "json",
            "--files",
            &format!("@{}", list.display()),
            "@-",
        ])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .spawn()
        .unwrap();
    child
        .stdin
        .take()
        .unwrap()
        .write_all(b"app/Foo.php:9-10,28\n")
        .unwrap();
    let output = child.wait_with_output().unwrap();
    assert_eq!(output.status.code(), Some(1), "baz is uncovered");
    let result = json(&output);
    assert_eq!(
        function_keys(&result),
        [
            "App\\Foo::bar",
            "App\\Foo::baz",
            "App\\helper",
            "{closure}@app/Foo.php:27-27"
        ],
        "entries from both lists are united"
    );
    assert_eq!(
        result["unmeasured"],
        serde_json::json!([{"path": "README.md", "reason": "not a .php file"}]),
        "unmeasured"
    );
}

#[test]
fn refuses_a_source_that_changed_since_the_report_with_exit_code_two() {
    let (directory, report) = project("gate_stale", Extras::default());
    fs::write(directory.join("app/Foo.php"), "<?php\n// edited\n").unwrap();
    let output = gate(&directory, &report, &["--files", "app/Foo.php:21"]);
    assert_eq!(
        output.status.code(),
        Some(2),
        "a hash mismatch cannot be gated"
    );
    let message = stderr(&output);
    assert!(
        message.contains("changed since the report was written"),
        "{message}"
    );
    assert!(message.contains("app/Foo.php"), "{message}");
}

#[test]
fn reports_a_missing_source_with_exit_code_two() {
    let (directory, report) = project("gate_missing_source", Extras::default());
    fs::remove_file(directory.join("app/Foo.php")).unwrap();
    let output = gate(&directory, &report, &["--files", "app/Foo.php:21"]);
    assert_eq!(
        output.status.code(),
        Some(2),
        "a missing source cannot be gated"
    );
    assert!(
        stderr(&output).contains("cannot read source"),
        "{}",
        stderr(&output)
    );
}

#[test]
fn rejects_bad_input_with_exit_code_two() {
    let (directory, report) = project("gate_bad_input", Extras::default());
    let output = gate(&directory, &report, &["--files", "app/Foo.php:5-3"]);
    assert_eq!(
        output.status.code(),
        Some(2),
        "an inverted range is invalid"
    );
    assert!(
        stderr(&output).contains("\"5-3\" is not a line range"),
        "{}",
        stderr(&output)
    );
    let output = gate(&directory, &report, &["--files", "a", "--diff", "x.diff"]);
    assert_eq!(
        output.status.code(),
        Some(2),
        "--files and --diff exclude each other"
    );
    let output = gate(&directory, &report, &[]);
    assert_eq!(output.status.code(), Some(2), "a change set is required");
    let missing = directory.join("missing.json");
    let output = gate(&directory, &missing, &["--files", "app/Foo.php"]);
    assert_eq!(
        output.status.code(),
        Some(2),
        "an unreadable report is an error"
    );
}

const SUIT: &str = "<?php

namespace App;

enum Suit: string
{
    case Hearts = 'h';
    case Spades = 's';

    public function label(): string
    {
        return match ($this) {
            self::Hearts => 'Hearts',
            self::Spades => 'Spades',
        };
    }

    public function isRed(): bool
    {
        return match ($this) {
            self::Hearts => true,
        };
    }
}
";

const LABEL: &str = "<?php

namespace App;

final class Label
{
    public function of(Suit $suit): string
    {
        return match ($suit) {
            Suit::Hearts => 'red',
            Suit::Spades => 'black',
        };
    }
}
";

fn source_entry(path: &str, source: &str, functions: &str) -> String {
    return source_entry_with_lines(path, source, "", functions);
}

fn source_entry_with_lines(path: &str, source: &str, lines: &str, functions: &str) -> String {
    return format!(
        r#""{path}":{{"sha256":"{}","lines":{{{lines}}},"functions":{{{functions}}}}}"#,
        sha256(source.as_bytes())
    );
}

fn sources_project(name: &str, sources: &[(&str, &str, &str)]) -> (PathBuf, PathBuf) {
    let directory = workspace(name);
    let mut entries = Vec::with_capacity(sources.len());
    for &(path, source, functions) in sources {
        let target = directory.join(path);
        fs::create_dir_all(target.parent().unwrap()).unwrap();
        fs::write(target, source).unwrap();
        entries.push(source_entry(path, source, functions));
    }
    let report = directory.join("report.json");
    fs::write(
        &report,
        report_of(directory.to_str().unwrap(), &entries.join(",")),
    )
    .unwrap();
    return (directory, report);
}

fn typed_project(name: &str, sources: &[(&str, &str, &str)]) -> (PathBuf, PathBuf) {
    let (directory, report) = sources_project(name, sources);
    composer_mapping(&directory, "");
    return (directory, report);
}

fn enum_project(name: &str) -> (PathBuf, PathBuf) {
    return typed_project(
        name,
        &[
            (
                "app/Label.php",
                LABEL,
                r#""App\\Label::of":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":9,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":9,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":9,"span":null,"hits":[]}],"loops":[]}"#,
            ),
            (
                "app/Suit.php",
                SUIT,
                r#""App\\Suit::isRed":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":20,"span":null,"hits":[0,1]},{"id":"o2","site":3,"kind":"MatchNoArm","line":20,"span":null,"hits":[]}],"loops":[]},"App\\Suit::label":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":12,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":12,"span":null,"hits":[]}],"loops":[]}"#,
            ),
        ],
    );
}

const ANNOTATED: &str = "<?php

namespace App;

final class Annotated
{
    #[Route('/a')]
    #[Response]
    private function listFolders(): void
    {
    }
}
";

#[test]
fn a_change_inside_only_a_method_s_attribute_list_does_not_select_it() {
    let directory = workspace("gate_attributes");
    fs::write(directory.join("app/Annotated.php"), ANNOTATED).unwrap();
    let entry = source_entry_with_lines(
        "app/Annotated.php",
        ANNOTATED,
        r#""11":[]"#,
        r#""App\\Annotated::listFolders":{"span":[7,5,11,6],"outcomes":[],"loops":[]}"#,
    );
    let report = directory.join("report.json");
    fs::write(&report, report_of(directory.to_str().unwrap(), &entry)).unwrap();
    let attribute = gate(
        &directory,
        &report,
        &["--files", "app/Annotated.php:7", "--format", "json"],
    );
    assert_eq!(attribute.status.code(), Some(0), "{}", stdout(&attribute));
    assert_eq!(
        json(&attribute)["verdict"],
        "pass",
        "an attribute-only change selects nothing"
    );
    for line in ["9", "11"] {
        let output = gate(
            &directory,
            &report,
            &[
                "--files",
                &format!("app/Annotated.php:{line}"),
                "--format",
                "json",
            ],
        );
        assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
        let found = json(&output);
        assert_eq!(
            function(&found, "App\\Annotated::listFolders")["uncovered_lines"],
            serde_json::json!([11]),
            "a change on line {line} still selects the method and its closing brace counts"
        );
    }
}

const ANNOTATED_WITHOUT_LAST_ATTRIBUTE: &str = "<?php

namespace App;

final class Annotated
{
    #[Route('/a')]
    private function listFolders(): void
    {
    }
}
";

const ANNOTATED_WITH_CHANGED_SIGNATURE: &str = "<?php

namespace App;

final class Annotated
{
    #[Route('/a')]
    private function listFolders(int $count): void
    {
    }
}
";

fn annotated_project(name: &str, source: &str) -> (PathBuf, PathBuf, PathBuf) {
    let directory = workspace(name);
    fs::write(directory.join("app/Annotated.php"), source).unwrap();
    let entry = source_entry_with_lines(
        "app/Annotated.php",
        source,
        r#""10":[]"#,
        r#""App\\Annotated::listFolders":{"span":[7,5,10,6],"outcomes":[],"loops":[]}"#,
    );
    let report = directory.join("report.json");
    fs::write(&report, report_of(directory.to_str().unwrap(), &entry)).unwrap();
    let patch = directory.join("change.diff");
    return (directory, report, patch);
}

#[test]
fn deleting_the_last_attribute_line_above_a_method_does_not_select_it() {
    let (directory, report, patch) =
        annotated_project("gate_attribute_deleted", ANNOTATED_WITHOUT_LAST_ATTRIBUTE);
    fs::write(
        &patch,
        "--- a/app/Annotated.php\n+++ b/app/Annotated.php\n@@ -6,6 +6,5 @@\n {\n     #[Route('/a')]\n-    #[Response]\n     private function listFolders(): void\n     {\n     }\n",
    )
    .unwrap();
    let output = gate(
        &directory,
        &report,
        &["--diff", patch.to_str().unwrap(), "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result = json(&output);
    assert_eq!(
        result["verdict"],
        "pass",
        "the deleted attribute line selects nothing: {}",
        stdout(&output)
    );
    assert!(
        function_keys(&result).is_empty(),
        "the method is not selected: {:?}",
        function_keys(&result)
    );
}

#[test]
fn deleting_an_attribute_and_the_signature_above_a_method_still_selects_it() {
    let (directory, report, patch) =
        annotated_project("gate_signature_changed", ANNOTATED_WITH_CHANGED_SIGNATURE);
    fs::write(
        &patch,
        "--- a/app/Annotated.php\n+++ b/app/Annotated.php\n@@ -6,6 +6,5 @@\n {\n     #[Route('/a')]\n-    #[Response]\n-    private function listFolders(): void\n+    private function listFolders(int $count): void\n     {\n     }\n",
    )
    .unwrap();
    let output = gate(
        &directory,
        &report,
        &["--diff", patch.to_str().unwrap(), "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(1),
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    let result = json(&output);
    assert_eq!(
        function_keys(&result),
        ["App\\Annotated::listFolders"],
        "a removed run that carries the signature line selects the method: {}",
        stdout(&output)
    );
    assert_eq!(
        function(&result, "App\\Annotated::listFolders")["uncovered_lines"],
        serde_json::json!([10]),
        "the method is selected and its closing brace counts"
    );
}

#[test]
fn a_match_naming_every_case_of_its_enum_does_not_count_its_no_arm_outcome() {
    let (directory, report) = enum_project("gate_enum_match");
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Suit.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    let result = json(&output);
    let label = function(&result, "App\\Suit::label");
    assert_eq!(
        label["unseen_outcomes"],
        serde_json::json!([]),
        "`match ($this)` over every case cannot reach MatchNoArm"
    );
    assert_eq!(
        label["impossible_outcomes"],
        serde_json::json!([{"id": "o3", "kind": "MatchNoArm", "line": 12, "span": null, "by": "type", "type": "enum(App\\Suit)", "is": "exhaustive"}]),
        "the outcome stays visible"
    );
    let is_red = function(&result, "App\\Suit::isRed");
    assert_eq!(
        is_red["unseen_outcomes"],
        serde_json::json!([{"id": "o2", "kind": "MatchNoArm", "line": 20, "span": null}]),
        "a match missing a case still counts"
    );
    assert_eq!(
        is_red["impossible_outcomes"],
        serde_json::json!([]),
        "missing case"
    );
    assert_eq!(
        result["findings"], 1,
        "only the incomplete match is a finding"
    );
    let text = stdout(&gate(&directory, &report, &["--files", "app/Suit.php"]));
    assert!(
        text.contains(
            "    outcome o3 MatchNoArm at line 12 cannot be taken: every value of its subject's type enum(App\\Suit) has an arm\n"
        ),
        "{text}"
    );
}

const HANDOFF: &str = "<?php

namespace App;

enum Handoff: string
{
    case Pending = 'pending';
    case Authenticated = 'authenticated';
    case Confirmed = 'confirmed';
    case Failed = 'failed';
}
";

const CLAIM: &str = "<?php

namespace App;

final class Claim
{
    public static function run(string $id): Handoff
    {
        return Handoff::from($id);
    }
}
";

const POLL: &str = "<?php

namespace App;

final class Poll
{
    public function status(string $id): array
    {
        $status = Claim::run($id);

        return json_out(match ($status) {
            Handoff::Pending, Handoff::Authenticated => ['status' => 'pending'],
            Handoff::Failed => ['status' => 'failed'],
            Handoff::Confirmed => ['status' => 'confirmed'],
        });
    }
}
";

#[test]
fn a_match_on_a_returned_enum_inside_an_argument_does_not_count_its_no_arm_outcome() {
    let (directory, report) = typed_project(
        "gate_enum_returned",
        &[
            ("app/Claim.php", CLAIM, ""),
            ("app/Handoff.php", HANDOFF, ""),
            (
                "app/Poll.php",
                POLL,
                r#""App\\Poll::status":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":11,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":{"MatchArm":2},"line":11,"span":null,"hits":[0]},{"id":"o4","site":3,"kind":"MatchNoArm","line":11,"span":null,"hits":[]}],"loops":[]}"#,
            ),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Poll.php", "--format", "json"],
    );
    let result = json(&output);
    let status = function(&result, "App\\Poll::status");
    assert_eq!(
        status["unseen_outcomes"],
        serde_json::json!([]),
        "a match whose subject is the enum a static method declares and whose arms name every case, inside a call \
         argument, cannot reach MatchNoArm: {}",
        stdout(&output)
    );
    assert_eq!(
        status["impossible_outcomes"][0]["type"],
        "enum(App\\Handoff)",
        "{}",
        stdout(&output)
    );
}

#[test]
fn a_match_on_a_native_from_call_does_not_count_its_no_arm_outcome() {
    let (directory, report) = typed_project(
        "gate_enum_from",
        &[
            ("app/DocumentType.php", DOCUMENT_TYPE, ""),
            (
                "app/Resource.php",
                RESOURCE,
                r#""App\\Resource::make":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":9,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":9,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":9,"span":null,"hits":[]}],"loops":[]}"#,
            ),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Resource.php", "--format", "json"],
    );
    let result = json(&output);
    let make = function(&result, "App\\Resource::make");
    assert_eq!(
        make["unseen_outcomes"],
        serde_json::json!([]),
        "`from()` returns the enum or throws, so no value can reach MatchNoArm: {}",
        stdout(&output)
    );
    assert_eq!(
        make["impossible_outcomes"][0]["type"],
        "enum(App\\DocumentType)",
        "{}",
        stdout(&output)
    );
}

#[test]
fn a_match_on_a_try_from_call_counts_its_no_arm_outcome() {
    let tried = RESOURCE.replace("DocumentType::from", "DocumentType::tryFrom");
    let (directory, report) = typed_project(
        "gate_enum_try_from",
        &[
            ("app/DocumentType.php", DOCUMENT_TYPE, ""),
            (
                "app/Resource.php",
                tried.as_str(),
                r#""App\\Resource::make":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":9,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":9,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":9,"span":null,"hits":[]}],"loops":[]}"#,
            ),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Resource.php", "--format", "json"],
    );
    let result = json(&output);
    let make = function(&result, "App\\Resource::make");
    assert_eq!(
        make["unseen_outcomes"],
        serde_json::json!([{"id": "o3", "kind": "MatchNoArm", "line": 9, "span": null}]),
        "`tryFrom()` returns `?DocumentType`, so the null arm is still taken: {}",
        stdout(&output)
    );
    assert_eq!(
        make["impossible_outcomes"],
        serde_json::json!([]),
        "{}",
        stdout(&output)
    );
}

const DOCUMENT_TYPE: &str = "<?php

namespace App;

enum DocumentType: string
{
    case Folder = 'folder';
    case File = 'file';
}
";

const RESOURCE: &str = "<?php

namespace App;

final class Resource
{
    public static function make(string $kind, string $id): ?string
    {
        return match (DocumentType::from($kind)) {
            DocumentType::Folder => $id,
            DocumentType::File => null,
        };
    }
}
";

#[test]
fn a_match_on_a_returned_value_that_may_not_be_the_enum_counts_its_no_arm_outcome() {
    let mixed = CLAIM.replace("): Handoff", "): mixed");
    let rewritten = POLL.replace(
        "        $status = Claim::run($id);\n",
        "        $status = Claim::run($id);\n        $status = $id;\n",
    );
    for (name, claim, poll) in [
        ("gate_enum_returned_mixed", mixed.as_str(), POLL),
        ("gate_enum_returned_twice", CLAIM, rewritten.as_str()),
    ] {
        let line = if poll == POLL { 11 } else { 12 };
        let functions = format!(
            r#""App\\Poll::status":{{"span":null,"outcomes":[{{"id":"o1","site":3,"kind":{{"MatchArm":0}},"line":{line},"span":null,"hits":[0]}},{{"id":"o2","site":3,"kind":{{"MatchArm":1}},"line":{line},"span":null,"hits":[1]}},{{"id":"o3","site":3,"kind":{{"MatchArm":2}},"line":{line},"span":null,"hits":[0]}},{{"id":"o4","site":3,"kind":"MatchNoArm","line":{line},"span":null,"hits":[]}}],"loops":[]}}"#
        );
        let (directory, report) = typed_project(
            name,
            &[
                ("app/Claim.php", claim, ""),
                ("app/Handoff.php", HANDOFF, ""),
                ("app/Poll.php", poll, functions.as_str()),
            ],
        );
        let output = gate(
            &directory,
            &report,
            &["--files", "app/Poll.php", "--format", "json"],
        );
        assert_eq!(
            function(&json(&output), "App\\Poll::status")["unseen_outcomes"],
            serde_json::json!([{"id": "o4", "kind": "MatchNoArm", "line": line, "span": null}]),
            "{name}: a subject that is not only the enum the method declares still counts"
        );
    }
}

const SSO_STATUS: &str = "<?php

namespace App;

enum SsoHandoffStatus: string
{
    case Pending = 'pending';
    case Authenticated = 'authenticated';
    case Confirmed = 'confirmed';
    case Failed = 'failed';
}
";

const CLAIM_SSO_HANDOFF: &str = "<?php

namespace App;

/**
 * @method static SsoHandoffStatus run(SsoHandoff $handoff)
 */
final class ClaimSsoHandoff
{
    use Actionable;
}
";

const CLAIM_SSO_HANDOFF_DECLARED: &str = "<?php

namespace App;

enum OtherStatus: string
{
    case Done = 'done';
}

/**
 * @method static SsoHandoffStatus run(SsoHandoff $handoff)
 */
final class ClaimSsoHandoff
{
    use Actionable;

    public static function run(SsoHandoff $handoff): OtherStatus
    {
        return OtherStatus::Done;
    }
}
";

const RESPONDS_WITH_CLAIM: &str = "<?php

namespace App;

final class Responder
{
    public function claimResponse(array $handoff): array
    {
        return json_out(match (ClaimSsoHandoff::run($handoff)) {
            SsoHandoffStatus::Pending, SsoHandoffStatus::Authenticated => ['status' => 'pending'],
            SsoHandoffStatus::Failed => ['status' => 'failed'],
            SsoHandoffStatus::Confirmed => ['status' => 'confirmed'],
        });
    }
}
";

const RESPONDS_FUNCTIONS: &str = r#""App\\Responder::claimResponse":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":9,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":9,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":{"MatchArm":2},"line":9,"span":null,"hits":[0]},{"id":"o4","site":3,"kind":"MatchNoArm","line":9,"span":null,"hits":[]}],"loops":[]}"#;

#[test]
fn a_match_on_a_static_call_typed_only_by_a_method_tag_counts_its_no_arm_outcome() {
    let mixed = CLAIM_SSO_HANDOFF.replace(
        "@method static SsoHandoffStatus run",
        "@method static mixed run",
    );
    let variants = [
        ("gate_enum_method_tag", CLAIM_SSO_HANDOFF),
        ("gate_enum_method_tag_mixed", mixed.as_str()),
        ("gate_enum_method_tag_declared", CLAIM_SSO_HANDOFF_DECLARED),
    ];
    for (name, claim) in variants {
        let (directory, report) = typed_project(
            name,
            &[
                ("app/ClaimSsoHandoff.php", claim, ""),
                ("app/Responder.php", RESPONDS_WITH_CLAIM, RESPONDS_FUNCTIONS),
                ("app/SsoHandoffStatus.php", SSO_STATUS, ""),
            ],
        );
        let output = gate(
            &directory,
            &report,
            &["--files", "app/Responder.php", "--format", "json"],
        );
        assert_eq!(
            function(&json(&output), "App\\Responder::claimResponse")["unseen_outcomes"],
            serde_json::json!([{"id": "o4", "kind": "MatchNoArm", "line": 9, "span": null}]),
            "{name}: PHP does not check what __callStatic returns against a tag, and a vague tag or a declared run() of another type does not name the enum"
        );
    }
}

#[test]
fn a_typed_parameter_resolves_its_enum_from_a_file_the_change_does_not_touch() {
    let (directory, report) = enum_project("gate_enum_parameter");
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Label.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result = json(&output);
    assert_eq!(
        function(&result, "App\\Label::of")["impossible_outcomes"][0]["type"],
        "enum(App\\Suit)",
        "the enum is read from app/Suit.php"
    );
}

const CLEAN_TYPE: &str = "<?php

namespace App;

enum CleanType: string
{
    case ADMIN = 'admin';
    case NORMAL = 'normal';
}
";

const USER_QUERIES: &str = "<?php

namespace App;

final class UserQueries
{
    public function isSsoUser(?bool $isSsoUser): string
    {
        return match ($isSsoUser) {
            null => 'all',
            true => 'sso',
            false => 'local',
        };
    }

    public function ofCleanType(?CleanType $cleanType): string
    {
        return match ($cleanType) {
            null => 'all',
            CleanType::ADMIN => 'admins',
            CleanType::NORMAL => 'normal',
        };
    }
}
";

const USER_QUERIES_FUNCTIONS: &str = r#""App\\UserQueries::isSsoUser":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":9,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":9,"span":null,"hits":[0]},{"id":"o3","site":3,"kind":{"MatchArm":2},"line":9,"span":null,"hits":[0]},{"id":"o4","site":3,"kind":"MatchNoArm","line":9,"span":null,"hits":[]}],"loops":[]},"App\\UserQueries::ofCleanType":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":18,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":18,"span":null,"hits":[0]},{"id":"o3","site":3,"kind":{"MatchArm":2},"line":18,"span":null,"hits":[0]},{"id":"o4","site":3,"kind":"MatchNoArm","line":18,"span":null,"hits":[]}],"loops":[]}"#;

#[test]
fn a_nullable_bool_or_enum_match_with_an_arm_for_every_value_counts_no_no_arm_outcome() {
    let (directory, report) = typed_project(
        "gate_nullable_match",
        &[
            ("app/CleanType.php", CLEAN_TYPE, ""),
            ("app/UserQueries.php", USER_QUERIES, USER_QUERIES_FUNCTIONS),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/UserQueries.php", "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(0),
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    let result = json(&output);
    for (key, r#type) in [
        ("App\\UserQueries::isSsoUser", "bool|null"),
        ("App\\UserQueries::ofCleanType", "enum(App\\CleanType)|null"),
    ] {
        let found = function(&result, key);
        assert_eq!(
            found["unseen_outcomes"],
            serde_json::json!([]),
            "{key}: null and every other value of the parameter's type has an arm"
        );
        assert_eq!(
            found["impossible_outcomes"][0]["type"], r#type,
            "{key}: the outcome stays visible with the type that proves it"
        );
    }
}

const PICKER: &str = "<?php

namespace App;

final class Picker
{
    public function pick(CleanType $type, ?CleanType $maybe): string
    {
        if ($type instanceof CleanType) {
            $type = $type ?? CleanType::ADMIN;
        }

        return ($maybe ?? $type)->value;
    }
}
";

const PICKER_FUNCTIONS: &str = r#""App\\Picker::pick":{"span":null,"outcomes":[{"id":"o1","site":2,"kind":"IfTrue","line":9,"span":null,"hits":[0]},{"id":"o2","site":2,"kind":"IfFalse","line":9,"span":null,"hits":[]},{"id":"o3","site":4,"kind":"CoalesceValue","line":10,"span":null,"hits":[0]},{"id":"o4","site":4,"kind":"CoalesceFallback","line":10,"span":null,"hits":[]},{"id":"o5","site":6,"kind":"CoalesceValue","line":13,"span":null,"hits":[0]},{"id":"o6","site":6,"kind":"CoalesceFallback","line":13,"span":null,"hits":[]}],"loops":[]}"#;

#[test]
fn an_if_or_coalesce_side_the_narrowed_type_rules_out_is_not_counted() {
    let (directory, report) = typed_project(
        "gate_typed_branches",
        &[
            ("app/CleanType.php", CLEAN_TYPE, ""),
            ("app/Picker.php", PICKER, PICKER_FUNCTIONS),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Picker.php", "--format", "json"],
    );
    let result = json(&output);
    let pick = function(&result, "App\\Picker::pick");
    assert_eq!(
        pick["unseen_outcomes"],
        serde_json::json!([{"id": "o6", "kind": "CoalesceFallback", "line": 13, "span": null}]),
        "`$maybe` is nullable, so its fallback still counts: {}",
        stdout(&output)
    );
    let impossible = pick["impossible_outcomes"].as_array().unwrap();
    assert_eq!(
        impossible
            .iter()
            .map(|found| return (
                found["id"].clone(),
                found["kind"].clone(),
                found["is"].clone()
            ))
            .collect::<Vec<_>>(),
        vec![
            (
                serde_json::json!("o2"),
                serde_json::json!("IfFalse"),
                serde_json::json!("truthy")
            ),
            (
                serde_json::json!("o4"),
                serde_json::json!("CoalesceFallback"),
                serde_json::json!("non_null")
            ),
        ],
        "`$type` is always a CleanType, so the `if` cannot be false and the `??` cannot fall back: {}",
        stdout(&output)
    );
    assert_eq!(
        impossible[1]["type"],
        "enum(App\\CleanType)",
        "{}",
        stdout(&output)
    );
    assert_eq!(result["findings"], 1, "{}", stdout(&output));
    let text = stdout(&gate(&directory, &report, &["--files", "app/Picker.php"]));
    assert!(
        text.contains(
            "    outcome o4 CoalesceFallback at line 10 cannot be taken: its operand has type enum(App\\CleanType), which is never null\n"
        ),
        "{text}"
    );
}

const TOKENS: &str = "<?php

namespace App;

final class Tokens
{
    public function ensureTokensLeft(bool $left): void
    {
        if ($left) {
            return;
        }

        $this->throwUsedUp();
    }

    public function returning(): void
    {
        $this->log();
    }

    private function throwUsedUp(): never
    {
        throw new \\RuntimeException('used up');
    }

    private function log(): void
    {
    }
}
";

#[test]
fn the_closing_brace_after_a_call_typed_never_is_not_a_line_to_run() {
    let directory = workspace("gate_never_call");
    fs::write(directory.join("app/Tokens.php"), TOKENS).unwrap();
    composer_mapping(&directory, "");
    let entry = source_entry_with_lines(
        "app/Tokens.php",
        TOKENS,
        r#""9":[0],"10":[0],"13":[0],"14":[],"18":[0],"19":[]"#,
        r#""App\\Tokens::ensureTokensLeft":{"span":[7,5,14,6],"outcomes":[],"loops":[]},"App\\Tokens::returning":{"span":[16,5,19,6],"outcomes":[],"loops":[]}"#,
    );
    let report = directory.join("report.json");
    fs::write(&report, report_of(directory.to_str().unwrap(), &entry)).unwrap();
    let output = gate(
        &directory,
        &report,
        &[
            "--files",
            "app/Tokens.php:13",
            "app/Tokens.php:18",
            "--format",
            "json",
        ],
    );
    let result = json(&output);
    let ensure = function(&result, "App\\Tokens::ensureTokensLeft");
    assert_eq!(
        ensure["uncovered_lines"],
        serde_json::json!([]),
        "control cannot reach the brace after a method declared `never`: {}",
        stdout(&output)
    );
    assert_eq!(
        ensure["unreachable_lines"],
        serde_json::json!([{"line": 14, "by": "type", "type": "never"}]),
        "the line stays visible with the type that proves it"
    );
    assert_eq!(
        function(&result, "App\\Tokens::returning")["uncovered_lines"],
        serde_json::json!([19]),
        "the brace after a call that returns still counts"
    );
    assert_eq!(result["findings"], 1, "{}", stdout(&output));
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Tokens.php:13"],
    ));
    assert!(
        text.contains("    line 14 cannot run: the statement before it has type never\n"),
        "{text}"
    );
}

const BOARD: &str = "<?php

namespace App;

final readonly class Board
{
    public function __construct(public Suit $suit) {}

    public function hue(Board $board): string
    {
        return match ($board->suit) {
            Suit::Hearts => 'red',
            Suit::Spades => 'black',
        };
    }
}
";

#[test]
fn a_property_fetch_on_a_typed_variable_does_not_count_its_no_arm_outcome() {
    let (directory, report) = typed_project(
        "gate_enum_property",
        &[
            (
                "app/Board.php",
                BOARD,
                r#""App\\Board::hue":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":11,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":11,"span":null,"hits":[]}],"loops":[]}"#,
            ),
            ("app/Suit.php", SUIT, ""),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Board.php", "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(0),
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    let result = json(&output);
    let hue = function(&result, "App\\Board::hue");
    assert_eq!(
        hue["unseen_outcomes"],
        serde_json::json!([]),
        "`match ($board->suit)` over every case cannot reach MatchNoArm"
    );
    assert_eq!(
        hue["impossible_outcomes"],
        serde_json::json!([{"id": "o3", "kind": "MatchNoArm", "line": 11, "span": null, "by": "type", "type": "enum(App\\Suit)", "is": "exhaustive"}]),
        "the outcome stays visible"
    );
    assert_eq!(result["findings"], 0, "nothing is counted");
}

const CAST_METRIC: &str = r"<?php

namespace App;

use App\Enums\Kind;
use App\Models\Metric;

final class Report
{
    public function hue(Metric $metric): string
    {
        return match ($metric->type) {
            Kind::One => 'red',
        };
    }

    public function hueOrNone(Metric $metric): string
    {
        return match ($metric->type) {
            null => 'none',
            Kind::One => 'red',
        };
    }
}
";

const CAST_KIND: &str = r"<?php

namespace App\Enums;

enum Kind: string
{
    case One = 'one';
}
";

const CAST_MODEL: &str = r"<?php

namespace App\Models;

use App\Enums\Kind;
use Illuminate\Database\Eloquent\Model;

final class Metric extends Model
{
    protected $casts = [
        'type' => Kind::class,
    ];
}
";

#[test]
fn a_model_attribute_cast_to_an_enum_counts_its_no_arm_outcome_until_null_has_an_arm() {
    let outcomes = r#""App\\Report::hue":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"MatchNoArm","line":12,"span":null,"hits":[]}],"loops":[]},"App\\Report::hueOrNone":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":19,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":19,"span":null,"hits":[0]},{"id":"o3","site":3,"kind":"MatchNoArm","line":19,"span":null,"hits":[]}],"loops":[]}"#;
    let (directory, report) = sources_project(
        "gate_enum_cast",
        &[
            ("app/Enums/Kind.php", CAST_KIND, ""),
            ("app/Models/Metric.php", CAST_MODEL, ""),
            ("app/Report.php", CAST_METRIC, outcomes),
        ],
    );
    composer_mapping(&directory, LARAVEL_MAPPING);
    copy_tree(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join(LARAVEL_STUBS),
        &directory.join("vendor/laravel"),
    );
    let bootstrap = directory.join("bootstrap");
    fs::create_dir_all(&bootstrap).unwrap();
    fs::write(
        bootstrap.join("app.php"),
        "<?php\n\nuse Illuminate\\Foundation\\Application;\n\nreturn Application::configure(basePath: dirname(__DIR__))->create();\n",
    )
    .unwrap();
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Report.php", "--format", "json"],
    );
    let result = json(&output);
    assert_eq!(
        result["findings"],
        1,
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    let hue = function(&result, "App\\Report::hue");
    assert_eq!(
        hue["unseen_outcomes"],
        serde_json::json!([{"id": "o2", "kind": "MatchNoArm", "line": 12, "span": null}]),
        "the cast reads a null column as null, which no arm names: {}",
        stdout(&output)
    );
    let covered = function(&result, "App\\Report::hueOrNone");
    assert_eq!(
        covered["unseen_outcomes"],
        serde_json::json!([]),
        "`$metric->type` is typed through its cast, so null and the only case cover the match: {}",
        stdout(&output)
    );
    assert_eq!(
        covered["impossible_outcomes"],
        serde_json::json!([{"id": "o3", "kind": "MatchNoArm", "line": 19, "span": null, "by": "type", "type": "enum(App\\Enums\\Kind)|null", "is": "exhaustive"}]),
        "the outcome stays visible"
    );
}

const ENUM_PARAM: &str = r"<?php

namespace App;

use App\Enums\Target;

final class Report
{
    public function isOn(Target $target): bool
    {
        return match ($target) {
            Target::FILE => true,
            Target::FOLDER => false,
        };
    }
}
";

const PARAM_TARGET: &str = r"<?php

namespace App\Enums;

enum Target: string
{
    case FILE = 'file';
    case FOLDER = 'folder';
}
";

#[test]
fn an_enum_parameter_resolves_its_cases_from_a_file_outside_the_report() {
    let outcomes = r#""App\\Report::isOn":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":11,"span":null,"hits":[0]},{"id":"o3","site":3,"kind":"MatchNoArm","line":11,"span":null,"hits":[]}],"loops":[]}"#;
    let (directory, report) = sources_project(
        "gate_enum_parameter_cases",
        &[("app/Report.php", ENUM_PARAM, outcomes)],
    );
    composer_mapping(&directory, LARAVEL_MAPPING);
    copy_tree(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join(LARAVEL_STUBS),
        &directory.join("vendor/laravel"),
    );
    let enums = directory.join("app/Enums");
    fs::create_dir_all(&enums).unwrap();
    fs::write(enums.join("Target.php"), PARAM_TARGET).unwrap();
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Report.php", "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(0),
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    assert_eq!(
        function(&json(&output), "App\\Report::isOn")["impossible_outcomes"][0]["type"],
        "enum(App\\Enums\\Target)",
        "the parameter's enum names its cases from app/Enums/Target.php"
    );
}

const NAMESAKE: &str = r"<?php

namespace App;

enum Collection: string
{
    case One = 'one';
    case Two = 'two';
}
";

const CAST_COLLECTION: &str = r"<?php

namespace App\Casts;

enum Collection: string
{
    case One = 'one';
}
";

const PALETTE: &str = r"<?php

namespace App;

use App\Casts\Collection;

final class Palette
{
    public function hue(Collection $collection): string
    {
        return match ($collection) {
            Collection::One => 'red',
        };
    }
}
";

const PALETTE_HUE: &str = r#""App\\Palette::hue":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"MatchNoArm","line":12,"span":null,"hits":[]}],"loops":[]}"#;

#[test]
fn a_same_basename_in_another_namespace_does_not_answer_for_the_class() {
    let (directory, report) = typed_project(
        "gate_enum_basename",
        &[
            ("app/Casts/Collection.php", CAST_COLLECTION, ""),
            ("app/Collection.php", NAMESAKE, ""),
            ("app/Palette.php", PALETTE, PALETTE_HUE),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Palette.php", "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(0),
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    let result = json(&output);
    let hue = function(&result, "App\\Palette::hue");
    assert_eq!(
        hue["impossible_outcomes"],
        serde_json::json!([{"id": "o2", "kind": "MatchNoArm", "line": 12, "span": null, "by": "type", "type": "enum(App\\Casts\\Collection)", "is": "exhaustive"}]),
        "the arms name every case of App\\Casts\\Collection, whose cases come from app/Casts/Collection.php: {}",
        stdout(&output)
    );
    assert_eq!(
        hue["unseen_outcomes"],
        serde_json::json!([]),
        "App\\Collection has a case more, and it does not answer for App\\Casts\\Collection"
    );
}

#[test]
fn a_report_file_naming_a_class_it_does_not_declare_leaves_the_class_unresolved() {
    let namesake = NAMESAKE.replace("    case Two = 'two';\n", "");
    let (directory, report) = typed_project(
        "gate_enum_basename_missing",
        &[
            ("app/Collection.php", namesake.as_str(), ""),
            ("app/Palette.php", PALETTE, PALETTE_HUE),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Palette.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    let result = json(&output);
    let hue = function(&result, "App\\Palette::hue");
    assert_eq!(
        hue["unseen_outcomes"],
        serde_json::json!([{"id": "o2", "kind": "MatchNoArm", "line": 12, "span": null}]),
        "app/Collection.php declares App\\Collection, not App\\Casts\\Collection: {}",
        stdout(&output)
    );
    assert_eq!(
        hue["impossible_outcomes"],
        serde_json::json!([]),
        "a file the class is not declared in does not prove the match exhaustive"
    );
}

const KINDS_SUIT: &str = r"<?php

namespace App\Kinds;

enum Suit: string
{
    case Hearts = 'h';
    case Spades = 's';
}
";

const CARDS_DECK_RETURNS_SUIT: &str = r"<?php

namespace App\Cards;

use App\Kinds\Suit as Kind;

final class Deck
{
    public static function pick(): Kind
    {
        throw new \LogicException('no card');
    }
}
";

const CARDS_STALE_DECK_RETURNS_PILE: &str = r"<?php

namespace App\Cards;

use App\Decks\Pile as Kind;

final class Deck
{
    public static function pick(): Kind
    {
        throw new \LogicException('no card');
    }
}
";

const CARDS_TABLE: &str = r"<?php

namespace App\Cards;

use App\Kinds\Suit as Kind;

final class Table
{
    public function dealt(): string
    {
        return match (Deck::pick()) {
            Kind::Hearts => 'h',
            Kind::Spades => 's',
        };
    }
}
";

const CARDS_TABLE_DEALT: &str = r#""App\\Cards\\Table::dealt":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":11,"span":null,"hits":[0]},{"id":"o3","site":3,"kind":"MatchNoArm","line":11,"span":null,"hits":[]}],"loops":[]}"#;

#[test]
fn a_class_two_files_declare_is_typed_the_same_whichever_file_sorts_first() {
    let variants = [
        (
            "gate_ambiguous_returns_first",
            [
                ("app/Alpha/Deck.php", CARDS_STALE_DECK_RETURNS_PILE, ""),
                ("app/Cards/Deck.php", CARDS_DECK_RETURNS_SUIT, ""),
                ("app/Cards/Table.php", CARDS_TABLE, CARDS_TABLE_DEALT),
                ("app/Kinds/Suit.php", KINDS_SUIT, ""),
            ],
        ),
        (
            "gate_ambiguous_returns_last",
            [
                ("app/Cards/Deck.php", CARDS_DECK_RETURNS_SUIT, ""),
                ("app/Cards/Table.php", CARDS_TABLE, CARDS_TABLE_DEALT),
                ("app/Kinds/Suit.php", KINDS_SUIT, ""),
                ("app/Zeta/Deck.php", CARDS_STALE_DECK_RETURNS_PILE, ""),
            ],
        ),
    ];
    for (name, sources) in variants {
        let (directory, report) = typed_project(name, &sources);
        let output = gate(
            &directory,
            &report,
            &["--files", "app/Cards/Table.php", "--format", "json"],
        );
        let result = json(&output);
        let dealt = function(&result, "App\\Cards\\Table::dealt");
        assert_eq!(
            (
                &result["verdict"],
                &dealt["unseen_outcomes"],
                &dealt["impossible_outcomes"]
            ),
            (
                &serde_json::json!("pass"),
                &serde_json::json!([]),
                &serde_json::json!([{"id": "o3", "kind": "MatchNoArm", "line": 11, "span": null, "by": "type", "type": "enum(App\\Kinds\\Suit)", "is": "exhaustive"}]),
            ),
            "{name}: the analyzer answers from the same declaration of App\\Cards\\Deck whichever path sorts first: {}",
            stdout(&output)
        );
    }
}

const MULTI_CONDITION: &str = r"<?php

namespace App;

final class Offers
{
    public function hasPicksFor(int $type): bool
    {
        return match ($type) {
            1,
            2,
            3,
            4 => true,
            default => false,
        };
    }
}
";

fn multi_condition_outcomes(taken: bool) -> &'static str {
    let lines = if taken {
        r#"[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":10,"span":null,"hits":[]},{"id":"o2","site":3,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[]},{"id":"o3","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[0]},{"id":"o4","site":3,"kind":{"MatchArm":0},"line":13,"span":null,"hits":[]},{"id":"o5","site":3,"kind":{"MatchArm":1},"line":14,"span":null,"hits":[0]}]"#
    } else {
        r#"[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":10,"span":null,"hits":[]},{"id":"o2","site":3,"kind":{"MatchArm":0},"line":11,"span":null,"hits":[]},{"id":"o3","site":3,"kind":{"MatchArm":0},"line":12,"span":null,"hits":[]},{"id":"o4","site":3,"kind":{"MatchArm":0},"line":13,"span":null,"hits":[]},{"id":"o5","site":3,"kind":{"MatchArm":1},"line":14,"span":null,"hits":[0]}]"#
    };
    let _ = lines;
    return lines;
}

#[test]
fn an_arm_whose_conditions_span_lines_is_taken_when_any_line_ran() {
    let functions = format!(
        r#""App\\Offers::hasPicksFor":{{"span":null,"outcomes":{},"loops":[]}}"#,
        multi_condition_outcomes(true)
    );
    let (directory, report) = sources_project(
        "gate_match_multiline_taken",
        &[("app/Offers.php", MULTI_CONDITION, functions.as_str())],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Offers.php", "--format", "json"],
    );
    assert_eq!(
        output.status.code(),
        Some(0),
        "{}{}",
        stdout(&output),
        stderr(&output)
    );
    assert_eq!(
        function(&json(&output), "App\\Offers::hasPicksFor")["unseen_outcomes"],
        serde_json::json!([]),
        "one of the arm's lines ran, so the arm is taken"
    );
}

#[test]
fn an_arm_whose_conditions_span_lines_is_reported_once_when_untaken() {
    let functions = format!(
        r#""App\\Offers::hasPicksFor":{{"span":null,"outcomes":{},"loops":[]}}"#,
        multi_condition_outcomes(false)
    );
    let (directory, report) = sources_project(
        "gate_match_multiline_untaken",
        &[("app/Offers.php", MULTI_CONDITION, functions.as_str())],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Offers.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    assert_eq!(
        function(&json(&output), "App\\Offers::hasPicksFor")["unseen_outcomes"],
        serde_json::json!([{"id": "o1", "kind": {"MatchArm": 0}, "line": 10, "span": null}]),
        "the untaken arm is listed once, on its first line"
    );
}

#[test]
fn an_enum_that_gains_a_case_makes_the_no_arm_outcome_count_again() {
    let grown = SUIT.replace(
        "    case Spades = 's';\n",
        "    case Spades = 's';\n    case Clubs = 'c';\n",
    );
    let (directory, report) = sources_project(
        "gate_enum_grown",
        &[(
            "app/Suit.php",
            grown.as_str(),
            r#""App\\Suit::label":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":13,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":13,"span":null,"hits":[1]},{"id":"o3","site":3,"kind":"MatchNoArm","line":13,"span":null,"hits":[]}],"loops":[]}"#,
        )],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Suit.php:13", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    assert_eq!(
        function(&json(&output), "App\\Suit::label")["unseen_outcomes"],
        serde_json::json!([{"id": "o3", "kind": "MatchNoArm", "line": 13, "span": null}]),
        "Clubs reaches no arm"
    );
}

const SHEETS: &str = "<?php

namespace App;

abstract class Sheets
{
    /** @return non-empty-list<string> */
    protected function sheetsFor(string $file): array
    {
        return [$file];
    }
}
";

const BUILDER: &str = "<?php

namespace App;

final class Builder extends Sheets
{
    /** @return positive-int */
    private function width(): int
    {
        return 1;
    }

    public function build(array $files, array $rows): array
    {
        $out = [];
        foreach ($this->sheetsFor('x') as $sheet) {
            $out[] = $sheet;
        }
        foreach ($rows as $row) { // opcov: non-empty rows come from a fixed table
            $out[] = $row;
        }
        foreach ($files as $file) {
            $out[] = $file;
        }
        // opcov: non-empty the loop that stood here is gone
        return $out;
    }
}
";

const BUILD: &str = r#""App\\Builder::build":{"span":null,"outcomes":[{"id":"o1","site":4,"kind":"LoopBack","line":16,"span":null,"hits":[0]},{"id":"o2","site":4,"kind":"LoopExit","line":16,"span":null,"hits":[0]},{"id":"o3","site":9,"kind":"LoopBack","line":19,"span":null,"hits":[0]},{"id":"o4","site":9,"kind":"LoopExit","line":19,"span":null,"hits":[0]},{"id":"o5","site":14,"kind":"LoopBack","line":22,"span":null,"hits":[0]},{"id":"o6","site":14,"kind":"LoopExit","line":22,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":4,"kind":"Foreach","line":16,"zero":[],"second":[0]},{"id":"l2","site":9,"kind":"Foreach","line":19,"zero":[],"second":[0]},{"id":"l3","site":14,"kind":"Foreach","line":22,"zero":[],"second":[0]}]}"#;

const AUTOLOAD_MAP: &str = "<?php\n\n$vendorDir = dirname(__DIR__);\n$baseDir = dirname($vendorDir);\n\nreturn array(\n@ENTRIES@);\n";

fn composer(directory: &Path) {
    composer_mapping(directory, "");
}

fn composer_mapping(directory: &Path, mapped: &str) {
    fs::write(
        directory.join("composer.json"),
        r#"{"autoload": {"psr-4": {"App\\": "app/"}}}"#,
    )
    .unwrap();
    let maps = directory.join("vendor/composer");
    fs::create_dir_all(&maps).unwrap();
    let psr4 = format!("{mapped}    'App\\\\' => array($baseDir . '/app'),\n");
    for (map, entries) in [
        ("autoload_psr4.php", psr4.as_str()),
        ("autoload_classmap.php", ""),
        ("autoload_files.php", ""),
    ] {
        fs::write(maps.join(map), AUTOLOAD_MAP.replace("@ENTRIES@", entries)).unwrap();
    }
}

fn builder_project(name: &str) -> (PathBuf, PathBuf) {
    let (directory, report) = sources_project(name, &[("app/Builder.php", BUILDER, BUILD)]);
    fs::write(directory.join("app/Sheets.php"), SHEETS).unwrap();
    return (directory, report);
}

fn build_loops(output: &std::process::Output) -> Value {
    let result = json(output);
    let build = function(&result, "App\\Builder::build");
    return serde_json::json!({
        "loops_non_empty": build["loops_non_empty"],
        "loops_never_zero": build["loops_never_zero"],
        "stray_markers": build["stray_markers"],
        "findings": result["findings"],
    });
}

#[test]
fn a_foreach_over_a_method_a_parent_class_in_another_file_declares_non_empty_is_listed() {
    let (directory, report) = builder_project("gate_non_empty");
    composer(&directory);
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    assert_eq!(
        build_loops(&output),
        serde_json::json!({
            "loops_non_empty": [
                {"id": "l1", "kind": "Foreach", "line": 16, "because": {"by": "type", "type": "non-empty-list<string>"}},
                {"id": "l2", "kind": "Foreach", "line": 19, "because": {"by": "marker", "reason": "rows come from a fixed table"}}
            ],
            "loops_never_zero": [{"id": "l3", "kind": "Foreach", "line": 22, "iterates": "array<array-key, mixed>"}],
            "stray_markers": [{"line": 25, "problem": "no loop starts on this line"}],
            "findings": 2,
        }),
        "the inherited return type and the marker acknowledge their loops; an undocumented parameter and a stray marker are the findings"
    );
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15"],
    ));
    for line in [
        "    loop l1 (Foreach, line 16) cannot run zero times: it iterates non-empty-list<string>\n",
        "    loop l2 (Foreach, line 19) cannot run zero times: marked non-empty: rows come from a fixed table\n",
        "    loop l3 (Foreach, line 22) never ran zero times; it iterates array<array-key, mixed>, which may be empty\n",
        "    opcov marker on line 25: no loop starts on this line\n",
    ] {
        assert!(text.contains(line), "{line:?} in {text}");
    }
}

#[test]
fn without_a_composer_project_a_foreach_is_not_typed_and_still_counts() {
    let (directory, report) = builder_project("gate_non_empty_untyped");
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    let loops = build_loops(&output);
    assert_eq!(
        loops["loops_never_zero"],
        serde_json::json!([
            {"id": "l1", "kind": "Foreach", "line": 16},
            {"id": "l3", "kind": "Foreach", "line": 22}
        ]),
        "no index can type $this->sheetsFor()"
    );
    assert_eq!(loops["findings"], 3, "l1, l3 and the stray marker");
}

#[test]
fn a_composer_project_that_cannot_be_indexed_fails_the_gate_with_exit_code_two() {
    let (directory, report) = builder_project("gate_non_empty_broken");
    composer(&directory);
    fs::remove_file(directory.join("vendor/composer/autoload_psr4.php")).unwrap();
    let output = gate(&directory, &report, &["--files", "app/Builder.php:15"]);
    assert_eq!(output.status.code(), Some(2), "{}", stdout(&output));
    assert!(
        stderr(&output).contains("cannot type the changed outcomes in ")
            && stderr(&output).contains(
                "; the analyzer's types were needed to decide loop l1 (Foreach, line 16) of app/Builder.php and 2 more"
            ),
        "l1, the marked l2, whose marker may be redundant, and l3: {}",
        stderr(&output)
    );
}

#[test]
fn a_function_whose_loops_ran_zero_times_needs_no_project() {
    let (directory, report) = builder_project("gate_non_empty_unneeded");
    composer(&directory);
    fs::remove_file(directory.join("vendor/composer/autoload_psr4.php")).unwrap();
    edit_report(&report, r#""line":16,"zero":[]"#, r#""line":16,"zero":[0]"#);
    edit_report(&report, r#""line":19,"zero":[]"#, r#""line":19,"zero":[0]"#);
    edit_report(&report, r#""line":22,"zero":[]"#, r#""line":22,"zero":[0]"#);
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    assert_eq!(
        build_loops(&output)["findings"],
        2,
        "only the stray marker and the marker on l2, which ran zero times; the broken project is never opened"
    );
}

#[test]
fn a_running_server_types_the_loops_like_an_index_built_in_process() {
    let (directory, report) = builder_project("gate_non_empty_served");
    composer(&directory);
    let runtime = runtime_directory("gate-non-empty-served");
    let opcov = |arguments: &[&str]| {
        let mut command = Command::new(BINARY);
        command.env("XDG_RUNTIME_DIR", &runtime).args(arguments);
        return command;
    };
    let root = directory.to_str().unwrap();
    let log = directory.join("serve.log");
    let mut running = opcov(&["serve", "--root", root])
        .stdout(Stdio::null())
        .stderr(fs::File::create(&log).unwrap())
        .spawn()
        .unwrap();
    let started = std::time::Instant::now();
    while fs::read_dir(&runtime).unwrap().next().is_none() {
        assert!(
            started.elapsed() < std::time::Duration::from_mins(2),
            "opcov serve did not listen"
        );
        assert!(running.try_wait().unwrap().is_none(), "opcov serve exited");
        std::thread::sleep(std::time::Duration::from_millis(50));
    }
    let arguments = [
        "gate",
        "--report",
        report.to_str().unwrap(),
        "--base",
        root,
        "--files",
        "app/Builder.php:15",
        "--format",
        "json",
    ];
    let served = opcov(&arguments).output().unwrap();
    let stop = opcov(&["serve", "--root", root, "--stop"])
        .output()
        .unwrap();
    assert_eq!(stdout(&stop), "opcov serve stopped\n");
    assert!(running.wait().unwrap().success());
    assert!(
        fs::read_to_string(&log)
            .unwrap()
            .contains("typed the outcomes of 1 file(s)"),
        "the server answered"
    );
    assert_eq!(served.status.code(), Some(1), "{}", stderr(&served));
    let in_process = opcov(&arguments).output().unwrap();
    assert_eq!(build_loops(&served), build_loops(&in_process));
    assert_eq!(
        build_loops(&served)["loops_non_empty"][0]["because"],
        serde_json::json!({"by": "type", "type": "non-empty-list<string>"})
    );
}

fn returning_project(name: &str, sheets_for: &str) -> (PathBuf, PathBuf) {
    let (directory, report) = builder_project(name);
    composer(&directory);
    fs::write(
        directory.join("app/Sheets.php"),
        format!(
            "<?php\n\nnamespace App;\n\nabstract class Sheets\n{{\n    protected function sheetsFor(string $file): array\n    {{\n{sheets_for}    }}\n}}\n"
        ),
    )
    .unwrap();
    return (directory, report);
}

#[test]
fn a_foreach_over_a_method_whose_every_return_is_non_empty_is_listed() {
    let (directory, report) = returning_project(
        "gate_non_empty_returns",
        "        if ($file === '') {\n            return ['default'];\n        }\n        return [$file];\n",
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    assert_eq!(
        build_loops(&output)["loops_non_empty"][0],
        serde_json::json!({"id": "l1", "kind": "Foreach", "line": 16, "because": {"by": "type", "type": "list{non-empty-string}|list{string('default')}"}}),
        "the declared type is a plain array, but both returns are non-empty literals, so the method is typed by them"
    );
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15"],
    ));
    let line = "    loop l1 (Foreach, line 16) cannot run zero times: it iterates list{non-empty-string}|list{string('default')}\n";
    assert!(text.contains(line), "{line:?} in {text}");
}

#[test]
fn a_foreach_over_a_method_with_a_return_that_may_be_empty_says_which() {
    let (directory, report) = returning_project(
        "gate_non_empty_unproven",
        "        return $file === '' ? [] : [$file];\n",
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    assert_eq!(
        build_loops(&output)["loops_never_zero"],
        serde_json::json!([
            {"id": "l1", "kind": "Foreach", "line": 16, "iterates": "list{0?: non-empty-string}"},
            {"id": "l3", "kind": "Foreach", "line": 22, "iterates": "array<array-key, mixed>"}
        ]),
        "the ternary can return [], so the method's type may be empty; an undocumented parameter may be empty"
    );
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15"],
    ));
    let line = "    loop l1 (Foreach, line 16) never ran zero times; it iterates list{0?: non-empty-string}, which may be empty\n";
    assert!(text.contains(line), "{line:?} in {text}");
}

const SLICER: &str = "<?php

namespace App;

final class Slicer
{
    /** @return non-empty-list<int> */
    private function ids(): array
    {
        return [1];
    }

    public function run(): void
    {
        foreach (array_slice($this->ids(), 0, -1) as $id) {
            echo $id;
        }
    }
}
";

const SLICED: &str = r#""App\\Slicer::run":{"span":[13,5,18,6],"outcomes":[{"id":"o1","site":3,"kind":"LoopBack","line":15,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":"LoopExit","line":15,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":3,"kind":"Foreach","line":15,"zero":[],"second":[0]}]}"#;

#[test]
fn a_foreach_over_a_slice_whose_emptiness_depends_on_the_data_says_so() {
    let (directory, report) =
        sources_project("gate_sliced_data", &[("app/Slicer.php", SLICER, SLICED)]);
    composer(&directory);
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Slicer.php:15", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    let result = json(&output);
    assert_eq!(
        function(&result, "App\\Slicer::run")["loops_never_zero"],
        serde_json::json!([
            {"id": "l1", "kind": "Foreach", "line": 15, "iterates": "list<int>"}
        ]),
        "array_slice of a non-empty list can drop its only element"
    );
    assert_eq!(result["findings"], 1);
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Slicer.php:15"],
    ));
    let line = "    loop l1 (Foreach, line 15) never ran zero times; it iterates list<int>, which may be empty\n";
    assert!(text.contains(line), "{line:?} in {text}");
}

const SWEEPER: &str = "<?php

namespace App;

final class Sweeper
{
    private const int MAX_SWEEPS = 3;

    public function sweep(int $limit): int
    {
        $total = 0;
        for ($sweep = 1; $sweep <= self::MAX_SWEEPS; $sweep++) {
            $total += $sweep;
        }
        for ($late = 5; $late < self::MAX_SWEEPS; $late++) {
            $total += $late;
        }
        for ($bounded = 0; $bounded < $limit; $bounded++) {
            $total += $bounded;
        }
        return $total;
    }
}
";

const SWEEP: &str = r#""App\\Sweeper::sweep":{"span":null,"outcomes":[{"id":"o1","site":4,"kind":"LoopBack","line":12,"span":null,"hits":[0]},{"id":"o2","site":4,"kind":"LoopExit","line":12,"span":null,"hits":[0]},{"id":"o3","site":9,"kind":"LoopBack","line":15,"span":null,"hits":[0]},{"id":"o4","site":9,"kind":"LoopExit","line":15,"span":null,"hits":[0]},{"id":"o5","site":14,"kind":"LoopBack","line":18,"span":null,"hits":[0]},{"id":"o6","site":14,"kind":"LoopExit","line":18,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":4,"kind":"PreTest","line":12,"zero":[],"second":[0]},{"id":"l2","site":9,"kind":"PreTest","line":15,"zero":[],"second":[0]},{"id":"l3","site":14,"kind":"PreTest","line":18,"zero":[],"second":[0]}]}"#;

#[test]
fn a_for_loop_whose_first_check_holds_on_constant_bounds_is_listed() {
    let (directory, report) = sources_project(
        "gate_constant_bounds",
        &[("app/Sweeper.php", SWEEPER, SWEEP)],
    );
    composer(&directory);
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Sweeper.php:11", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    let result = json(&output);
    let sweep = function(&result, "App\\Sweeper::sweep");
    assert_eq!(
        sweep["loops_non_empty"],
        serde_json::json!([
            {"id": "l1", "kind": "PreTest", "line": 12, "because": {"by": "bounds", "first": {"left": 1, "comparison": "<=", "right": 3}}}
        ]),
        "1 <= self::MAX_SWEEPS holds before the first iteration"
    );
    assert_eq!(
        sweep["loops_never_zero"],
        serde_json::json!([
            {"id": "l2", "kind": "PreTest", "line": 15},
            {"id": "l3", "kind": "PreTest", "line": 18}
        ]),
        "5 < 3 skips the loop, and a parameter bound can be anything"
    );
    assert_eq!(result["findings"], 2, "l2 and l3");
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Sweeper.php:11"],
    ));
    for line in [
        "    loop l1 (PreTest, line 12) cannot run zero times: its first check always holds: 1 <= 3\n",
        "    loop l2 (PreTest, line 15) never ran zero times\n",
        "    loop l3 (PreTest, line 18) never ran zero times\n",
    ] {
        assert!(text.contains(line), "{line:?} in {text}");
    }
}

const EXPORTER: &str = "<?php

namespace App;

use Illuminate\\Database\\Query\\Builder;
use Illuminate\\Support\\Collection;

final class Exporter
{
    public function grouped(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows): void {
            foreach ($rows->keyBy('client_id') as $clientRows) {
                $this->send($clientRows);
            }
            foreach ($rows->filter() as $kept) {
                $this->send($kept);
            }
        });
    }

    private function send(mixed $value): void
    {
    }
}
";

const EXPORT: &str = r#""{closure}@app/Exporter.php:12-19":{"span":null,"outcomes":[{"id":"o1","site":@FIRST@,"kind":"LoopBack","line":13,"span":null,"hits":[0]},{"id":"o2","site":@FIRST@,"kind":"LoopExit","line":13,"span":null,"hits":[0]},{"id":"o3","site":@SECOND@,"kind":"LoopBack","line":16,"span":null,"hits":[0]},{"id":"o4","site":@SECOND@,"kind":"LoopExit","line":16,"span":null,"hits":[0]}],"loops":[{"id":"l1","site":@FIRST@,"kind":"Foreach","line":13,"zero":[],"second":[0]},{"id":"l2","site":@SECOND@,"kind":"Foreach","line":16,"zero":[],"second":[0]}]}"#;

const LARAVEL_STUBS: &str = "../opcov-php/tests/fixtures/foreign_keys/vendor/laravel";
const LARAVEL_MAPPING: &str = "    'Illuminate\\\\Support\\\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Collections'),\n    'Illuminate\\\\Database\\\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Database'),\n";

fn copy_tree(from: &Path, to: &Path) {
    fs::create_dir_all(to).unwrap();
    for entry in fs::read_dir(from).unwrap() {
        let entry = entry.unwrap();
        let target = to.join(entry.file_name());
        if entry.file_type().unwrap().is_dir() {
            copy_tree(&entry.path(), &target);
        } else {
            fs::copy(entry.path(), target).unwrap();
        }
    }
}

#[test]
fn a_foreach_over_the_chunk_a_query_builder_passes_its_callback_is_listed() {
    let export = EXPORT.replace("@FIRST@", "3").replace("@SECOND@", "8");
    let (directory, report) = sources_project(
        "gate_chunk_callback",
        &[("app/Exporter.php", EXPORTER, &export)],
    );
    composer_mapping(&directory, LARAVEL_MAPPING);
    copy_tree(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join(LARAVEL_STUBS),
        &directory.join("vendor/laravel"),
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Exporter.php:13", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    let result = json(&output);
    let callback = function(&result, "{closure}@app/Exporter.php:12-19");
    assert_eq!(
        callback["loops_non_empty"],
        serde_json::json!([
            {"id": "l1", "kind": "Foreach", "line": 13, "because": {"by": "type", "type": "Illuminate\\Support\\Collection<array-key, stdClass>&Opcov\\Laravel\\NonEmptyCollection<array-key, stdClass>"}}
        ]),
        "chunk calls its callback only with a non-empty chunk, and keying its rows by a column keeps every row"
    );
    assert_eq!(
        callback["loops_never_zero"],
        serde_json::json!([
            {"id": "l2", "kind": "Foreach", "line": 16, "iterates": "Illuminate\\Support\\Collection<int, stdClass>"}
        ]),
        "the first loop's calls may change the chunk, and filter may drop every row"
    );
    let text = stdout(&gate(
        &directory,
        &report,
        &["--files", "app/Exporter.php:13"],
    ));
    for line in [
        "    loop l1 (Foreach, line 13) cannot run zero times: it iterates Illuminate\\Support\\Collection<array-key, stdClass>&Opcov\\Laravel\\NonEmptyCollection<array-key, stdClass>\n",
        "    loop l2 (Foreach, line 16) never ran zero times; it iterates Illuminate\\Support\\Collection<int, stdClass>, which may be empty\n",
    ] {
        assert!(text.contains(line), "{line:?} in {text}");
    }
}

const KEYED_EXPORTER: &str = "<?php

namespace App;

use App\\Models\\Client;
use App\\Models\\File;
use Illuminate\\Support\\Collection;

final class Exporter
{
    public function owners(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', $files->pluck('client_id')->all())->get() as $owner) {
                $this->send($owner);
            }
        });
    }

    public function reviewers(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', $files->pluck('reviewer_id')->all())->get() as $reviewer) {
                $this->send($reviewer);
            }
        });
    }

    private function send(mixed $value): void
    {
    }
}
";

const KEYED_MIGRATION: &str = "<?php

use Illuminate\\Database\\Migrations\\Migration;
use Illuminate\\Database\\Schema\\Blueprint;
use Illuminate\\Support\\Facades\\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('clients', function (Blueprint $table) {
            $table->id();
        });
        Schema::create('files', function (Blueprint $table) {
            $table->id();
            $table->foreignId('client_id')->constrained();
            $table->foreignId('reviewer_id')->nullable()->constrained('clients');
        });
    }
};
";

fn keyed_loop(closure: &str, line: u32, site: u32) -> String {
    return format!(
        r#""{{closure}}@app/Exporter.php:{closure}":{{"span":null,"outcomes":[{{"id":"o1","site":{site},"kind":"LoopBack","line":{line},"span":null,"hits":[0]}},{{"id":"o2","site":{site},"kind":"LoopExit","line":{line},"span":null,"hits":[0]}}],"loops":[{{"id":"l1","site":{site},"kind":"Foreach","line":{line},"zero":[],"second":[0]}}]}}"#
    );
}

#[test]
fn a_foreach_over_a_query_on_the_rows_a_chunk_points_at_is_held() {
    let functions = format!(
        "{},{}",
        keyed_loop("13-17", 14, 3),
        keyed_loop("22-26", 23, 3)
    );
    let (directory, report) = sources_project(
        "gate_chunk_keys",
        &[("app/Exporter.php", KEYED_EXPORTER, &functions)],
    );
    composer_mapping(&directory, LARAVEL_MAPPING);
    copy_tree(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join(LARAVEL_STUBS),
        &directory.join("vendor/laravel"),
    );
    for (path, source) in [
        (
            "bootstrap/app.php",
            "<?php\n\nuse Illuminate\\Foundation\\Application;\n\nreturn Application::configure(basePath: dirname(__DIR__))->create();\n",
        ),
        (
            "app/Models/Client.php",
            "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Eloquent\\Model;\n\nfinal class Client extends Model\n{\n}\n",
        ),
        (
            "app/Models/File.php",
            "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Eloquent\\Model;\n\nfinal class File extends Model\n{\n}\n",
        ),
        (
            "database/migrations/2024_01_01_000000_create_tables.php",
            KEYED_MIGRATION,
        ),
    ] {
        let target = directory.join(path);
        fs::create_dir_all(target.parent().unwrap()).unwrap();
        fs::write(target, source).unwrap();
    }
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Exporter.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    let result = json(&output);
    let clients = "Illuminate\\Database\\Eloquent\\Collection<int, App\\Models\\Client>";
    for (closure, line) in [("13-17", 14), ("22-26", 23)] {
        assert_eq!(
            function(&result, &format!("{{closure}}@app/Exporter.php:{closure}"))["loops_never_zero"],
            serde_json::json!([
                {"id": "l1", "kind": "Foreach", "line": line, "iterates": clients}
            ]),
            "whether a query on the ids a chunk holds finds a row is a fact about the data, not a type, even for a NOT NULL foreign key"
        );
    }
    let text = stdout(&gate(&directory, &report, &["--files", "app/Exporter.php"]));
    for line in [14, 23] {
        let expected = format!(
            "    loop l1 (Foreach, line {line}) never ran zero times; it iterates {clients}, which may be empty\n"
        );
        assert!(text.contains(&expected), "{expected:?} in {text}");
    }
}

const MARKED: &str = "<?php

namespace App;

final class Marked
{
    public function pick(CleanType $type, ?CleanType $maybe, bool $flag): string
    {
        if ($flag) { // opcov: impossible IfFalse every caller passes true
            $type = $type ?? CleanType::ADMIN; // opcov: impossible CoalesceFallback the type is never null
        }

        return ($maybe ?? $type)->value; // opcov: impossible CoalesceFallback maybe is set whenever this runs
    }

    public function arm(int $count): string
    {
        return match ($count) { // opcov: impossible MatchArm(1) a count is never one here
            0 => 'none',
            1 => 'one',
            default => 'many',
        };
    }
}
";

const MARKED_FUNCTIONS: &str = r#""App\\Marked::pick":{"span":null,"outcomes":[{"id":"o1","site":2,"kind":"IfTrue","line":9,"span":null,"hits":[0]},{"id":"o2","site":2,"kind":"IfFalse","line":9,"span":null,"hits":[]},{"id":"o3","site":4,"kind":"CoalesceValue","line":10,"span":null,"hits":[0]},{"id":"o4","site":4,"kind":"CoalesceFallback","line":10,"span":null,"hits":[]},{"id":"o5","site":6,"kind":"CoalesceValue","line":13,"span":null,"hits":[0]},{"id":"o6","site":6,"kind":"CoalesceFallback","line":13,"span":null,"hits":[]}],"loops":[]},"App\\Marked::arm":{"span":null,"outcomes":[{"id":"o1","site":3,"kind":{"MatchArm":0},"line":18,"span":null,"hits":[0]},{"id":"o2","site":3,"kind":{"MatchArm":1},"line":18,"span":null,"hits":[]},{"id":"o3","site":3,"kind":{"MatchArm":2},"line":18,"span":null,"hits":[0]}],"loops":[]}"#;

#[test]
fn a_marker_rules_out_the_outcome_it_names_and_is_a_finding_when_the_type_already_does() {
    let (directory, report) = typed_project(
        "gate_impossible_markers",
        &[
            ("app/CleanType.php", CLEAN_TYPE, ""),
            ("app/Marked.php", MARKED, MARKED_FUNCTIONS),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Marked.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stderr(&output));
    let result = json(&output);
    let pick = function(&result, "App\\Marked::pick");
    assert_eq!(
        serde_json::json!({
            "unseen_outcomes": pick["unseen_outcomes"],
            "impossible_outcomes": pick["impossible_outcomes"],
            "stray_markers": pick["stray_markers"],
        }),
        serde_json::json!({
            "unseen_outcomes": [],
            "impossible_outcomes": [
                {"id": "o2", "kind": "IfFalse", "line": 9, "span": null, "by": "marker", "reason": "every caller passes true"},
                {"id": "o4", "kind": "CoalesceFallback", "line": 10, "span": null, "by": "type", "type": "enum(App\\CleanType)", "is": "non_null"},
                {"id": "o6", "kind": "CoalesceFallback", "line": 13, "span": null, "by": "marker", "reason": "maybe is set whenever this runs"}
            ],
            "stray_markers": [
                {"line": 10, "problem": "the marker is redundant: outcome o4 CoalesceFallback cannot be taken: its operand has type enum(App\\CleanType), which is never null"}
            ],
        }),
        "the markers rule out a bool's false side and a nullable's fallback; the type already rules out the fallback of a CleanType"
    );
    let arm = function(&result, "App\\Marked::arm");
    assert_eq!(
        arm["impossible_outcomes"],
        serde_json::json!([{"id": "o2", "kind": {"MatchArm": 1}, "line": 18, "span": null, "by": "marker", "reason": "a count is never one here"}]),
        "a marker names a match arm by its number"
    );
    assert_eq!(arm["unseen_outcomes"], serde_json::json!([]));
    assert_eq!(result["findings"], 1, "only the redundant marker");
    let text = stdout(&gate(&directory, &report, &["--files", "app/Marked.php"]));
    for line in [
        "    outcome o2 IfFalse at line 9 cannot be taken: marked impossible: every caller passes true\n",
        "    opcov marker on line 10: the marker is redundant: outcome o4 CoalesceFallback cannot be taken: its operand has type enum(App\\CleanType), which is never null\n",
    ] {
        assert!(text.contains(line), "{line:?} in {text}");
    }
}

#[test]
fn without_a_composer_project_a_marker_rules_out_its_outcome_unchecked() {
    let (directory, report) = sources_project(
        "gate_impossible_markers_untyped",
        &[
            ("app/CleanType.php", CLEAN_TYPE, ""),
            ("app/Marked.php", MARKED, MARKED_FUNCTIONS),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Marked.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result = json(&output);
    assert_eq!(
        function(&result, "App\\Marked::pick")["impossible_outcomes"][1],
        serde_json::json!({"id": "o4", "kind": "CoalesceFallback", "line": 10, "span": null, "by": "marker", "reason": "the type is never null"}),
        "nothing types the outcome, so the marker cannot be redundant"
    );
}

const ENDED: &str = "<?php

namespace App;

final class Ended
{
    public function abort(): void
    {
        $this->fail();
    } // opcov: impossible fail() always throws

    public function stop(): void
    {
        $this->halt();
    } // opcov: impossible halt() never returns

    private function fail(): void
    {
        throw new \\RuntimeException('failed');
    }

    private function halt(): never
    {
        throw new \\RuntimeException('halted');
    }
}
";

#[test]
fn a_marker_on_a_closing_line_says_it_cannot_run() {
    let directory = workspace("gate_closing_marker");
    fs::write(directory.join("app/Ended.php"), ENDED).unwrap();
    composer_mapping(&directory, "");
    let entry = source_entry_with_lines(
        "app/Ended.php",
        ENDED,
        r#""9":[0],"10":[],"14":[0],"15":[]"#,
        r#""App\\Ended::abort":{"span":[7,5,10,6],"outcomes":[],"loops":[]},"App\\Ended::stop":{"span":[12,5,15,6],"outcomes":[],"loops":[]}"#,
    );
    let report = directory.join("report.json");
    fs::write(&report, report_of(directory.to_str().unwrap(), &entry)).unwrap();
    let output = gate(
        &directory,
        &report,
        &[
            "--files",
            "app/Ended.php:9",
            "app/Ended.php:14",
            "--format",
            "json",
        ],
    );
    let result = json(&output);
    let abort = function(&result, "App\\Ended::abort");
    assert_eq!(
        (
            abort["uncovered_lines"].clone(),
            abort["unreachable_lines"].clone()
        ),
        (
            serde_json::json!([]),
            serde_json::json!([{"line": 10, "by": "marker", "reason": "fail() always throws"}])
        ),
        "{}",
        stdout(&output)
    );
    let stop = function(&result, "App\\Ended::stop");
    assert_eq!(
        stop["unreachable_lines"],
        serde_json::json!([{"line": 15, "by": "type", "type": "never"}])
    );
    assert_eq!(
        stop["stray_markers"],
        serde_json::json!([{"line": 15, "problem": "the marker is redundant: line 15 cannot run: the statement before it has type never"}])
    );
    assert_eq!(result["findings"], 1, "{}", stdout(&output));
    let text = stdout(&gate(&directory, &report, &["--files", "app/Ended.php:9"]));
    assert!(
        text.contains("    line 10 cannot run: marked impossible: fail() always throws\n"),
        "{text}"
    );
}

#[test]
fn a_marker_on_an_outcome_a_test_took_is_stale() {
    let taken = MARKED_FUNCTIONS
        .replace(
            r#""kind":"IfFalse","line":9,"span":null,"hits":[]"#,
            r#""kind":"IfFalse","line":9,"span":null,"hits":[1]"#,
        )
        .replace(
            r#""kind":{"MatchArm":1},"line":18,"span":null,"hits":[]"#,
            r#""kind":{"MatchArm":1},"line":18,"span":null,"hits":[0,1]"#,
        );
    let (directory, report) = sources_project(
        "gate_stale_outcome_markers",
        &[
            ("app/CleanType.php", CLEAN_TYPE, ""),
            ("app/Marked.php", MARKED, &taken),
        ],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Marked.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(1), "{}", stdout(&output));
    let result = json(&output);
    let pick = function(&result, "App\\Marked::pick");
    assert_eq!(
        pick["stray_markers"],
        serde_json::json!([{"line": 9, "problem": "the marker is stale: outcome o2 IfFalse was taken in T\\B::two"}]),
        "a test took the side the marker rules out"
    );
    assert_eq!(
        pick["impossible_outcomes"],
        serde_json::json!([
            {"id": "o4", "kind": "CoalesceFallback", "line": 10, "span": null, "by": "marker", "reason": "the type is never null"},
            {"id": "o6", "kind": "CoalesceFallback", "line": 13, "span": null, "by": "marker", "reason": "maybe is set whenever this runs"}
        ]),
        "the markers on outcomes no test took still hold"
    );
    assert_eq!(
        function(&result, "App\\Marked::arm")["stray_markers"],
        serde_json::json!([{"line": 18, "problem": "the marker is stale: outcome o2 MatchArm(1) was taken in T\\A::one, T\\B::two"}])
    );
    assert_eq!(result["findings"], 2);
    let text = stdout(&gate(&directory, &report, &["--files", "app/Marked.php"]));
    assert!(
        text.contains("    opcov marker on line 9: the marker is stale: outcome o2 IfFalse was taken in T\\B::two\n"),
        "{text}"
    );
}

#[test]
fn a_loop_marker_on_a_loop_that_ran_zero_times_and_a_closing_marker_on_a_line_that_ran_are_stale() {
    let (directory, report) = sources_project(
        "gate_stale_loop_marker",
        &[(
            "app/Builder.php",
            BUILDER,
            &BUILD.replace(
                r#""line":19,"zero":[],"second":[0]"#,
                r#""line":19,"zero":[1],"second":[0]"#,
            ),
        )],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    let loops = build_loops(&output);
    assert_eq!(
        loops["stray_markers"],
        serde_json::json!([
            {"line": 19, "problem": "the marker is stale: loop l2 ran zero times in T\\B::two"},
            {"line": 25, "problem": "no loop starts on this line"}
        ]),
        "{}",
        stdout(&output)
    );
    assert_eq!(loops["loops_non_empty"], serde_json::json!([]));

    let directory = workspace("gate_stale_closing_marker");
    fs::write(directory.join("app/Ended.php"), ENDED).unwrap();
    let entry = source_entry_with_lines(
        "app/Ended.php",
        ENDED,
        r#""9":[0],"10":[0]"#,
        r#""App\\Ended::abort":{"span":[7,5,10,6],"outcomes":[],"loops":[]}"#,
    );
    let report = directory.join("report.json");
    fs::write(&report, report_of(directory.to_str().unwrap(), &entry)).unwrap();
    let result = json(&gate(
        &directory,
        &report,
        &["--files", "app/Ended.php:9", "--format", "json"],
    ));
    assert_eq!(
        function(&result, "App\\Ended::abort")["stray_markers"],
        serde_json::json!([{"line": 10, "problem": "the marker is stale: line 10 ran in T\\A::one"}])
    );
}

#[test]
fn a_loop_marker_the_iterated_type_already_proves_is_redundant() {
    let marked = BUILDER.replace(
        "foreach ($this->sheetsFor('x') as $sheet) {",
        "foreach ($this->sheetsFor('x') as $sheet) { // opcov: non-empty every file has a sheet",
    );
    let (directory, report) = sources_project(
        "gate_redundant_loop_marker",
        &[("app/Builder.php", &marked, BUILD)],
    );
    fs::write(directory.join("app/Sheets.php"), SHEETS).unwrap();
    composer(&directory);
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Builder.php:15", "--format", "json"],
    );
    let loops = build_loops(&output);
    assert_eq!(
        loops["loops_non_empty"][0],
        serde_json::json!({"id": "l1", "kind": "Foreach", "line": 16, "because": {"by": "type", "type": "non-empty-list<string>"}}),
        "{}",
        stdout(&output)
    );
    assert_eq!(
        loops["stray_markers"],
        serde_json::json!([
            {"line": 16, "problem": "the marker is redundant: loop l1 cannot run zero times: it iterates non-empty-list<string>"},
            {"line": 25, "problem": "no loop starts on this line"}
        ])
    );
}

const WAITING: &str = "<?php

namespace App;

final class Waiting
{
    public function tagBackupSkip(): int
    {
        $clients = $this->selectedClients();
        if ($clients->isEmpty()) {
            return 1;
        }

        $isExecuting = (bool) $this->option('execute');
        foreach ($clients as $client) { // opcov: non-empty the isEmpty() guard returns first, and option() only reads input
            $isExecuting = $client !== null;
        }

        return 0;
    }

    public function rawContent(int $clientId, $fileIds): array
    {
        $contentByFileId = [];
        foreach ($fileIds->chunk(500) as $fileIdChunk) {
            foreach ($this->fetchRawContentRows($clientId, $fileIdChunk) as $row) {
                foreach ($row->files as $file) { // opcov: non-empty files are eager-loaded with the filter that selected the row
                    $contentByFileId[$file->id] = $row->content;
                }
            }
        }

        return $contentByFileId;
    }

    /** @param list<array{0: string, 1: int}> $categoryMappings */
    public function writeValues(array $targetIds, array $valuesByTargetId, array $categoryMappings, array $metas): int
    {
        $written = 0;
        foreach ($metas as $meta) {
            foreach ($categoryMappings as $mappingIndex => [$mapping, $element]) { // opcov: non-empty a group exists only once an entry was written into it
                $written++;
            }
        }
        foreach ($targetIds as $targetId => $categoryItemId) {
            foreach ($valuesByTargetId[$targetId] as $mappingIndex => $values) { // opcov: non-empty the target ids are array_intersect_key of the written values
                $written++;
            }
        }

        return $written;
    }

    public function exportOwners($query): void
    {
        $query->chunk(100, function ($files): void {
            foreach (Owner::query()->whereIn('id', $files->pluck('owner_id'))->get() as $owner) { // opcov: non-empty owner_id is a NOT NULL foreign key, so every file has an owner
                $owner->touch();
            }
        });
    }

    public function groupRows($rows): int
    {
        $count = 0;
        foreach ($rows->groupBy('kind') as $kind => $group) {
            foreach ($group as $row) { // opcov: non-empty groupBy puts every row in the group of its kind
                $count++;
            }
        }

        return $count;
    }

    public function queueExtractionJobs($client, bool $force): int
    {
        $fileCount = $this->getFilesToExtract($client, $force)->count();
        if (empty($fileCount)) {
            return 0;
        }

        foreach ($this->getBoundaryFileIds($client, $force) as $boundaryFileId) { // opcov: non-empty count() was positive, so chunkById yields a boundary
            $fileCount--;
        }

        return $fileCount;
    }
}
";

fn marked_loops(source: &str, functions: &[(&str, &[&str])]) -> String {
    let line_of = |reason: &str| {
        let at = source.find(reason).unwrap();
        return source
            .get(..at)
            .unwrap()
            .matches('\n')
            .count()
            .saturating_add(1);
    };
    let mut site = 0_u32;
    let mut entries = Vec::with_capacity(functions.len());
    for &(key, reasons) in functions {
        let mut outcomes = Vec::new();
        let mut loops = Vec::new();
        for (index, reason) in reasons.iter().enumerate() {
            site = site.saturating_add(2);
            let line = line_of(reason);
            let number = index.saturating_add(1);
            let back = number.saturating_mul(2).saturating_sub(1);
            outcomes.push(format!(
                r#"{{"id":"o{back}","site":{site},"kind":"LoopBack","line":{line},"span":null,"hits":[0]}},{{"id":"o{}","site":{site},"kind":"LoopExit","line":{line},"span":null,"hits":[0]}}"#,
                back.saturating_add(1)
            ));
            loops.push(format!(
                r#"{{"id":"l{number}","site":{site},"kind":"Foreach","line":{line},"zero":[],"second":[0]}}"#
            ));
        }
        entries.push(format!(
            r#"{}:{{"span":null,"outcomes":[{}],"loops":[{}]}}"#,
            Value::String(key.to_owned()),
            outcomes.join(","),
            loops.join(",")
        ));
    }
    return entries.join(",");
}

#[test]
fn markers_acknowledge_the_loops_only_facts_about_the_data_make_non_empty() {
    let functions: [(&str, &[&str]); 6] = [
        (
            "App\\Waiting::tagBackupSkip",
            &["the isEmpty() guard returns first"],
        ),
        ("App\\Waiting::rawContent", &["files are eager-loaded"]),
        (
            "App\\Waiting::writeValues",
            &[
                "a group exists only once",
                "the target ids are array_intersect_key",
            ],
        ),
        (
            "{closure}@app/Waiting.php:56-60",
            &["owner_id is a NOT NULL foreign key"],
        ),
        ("App\\Waiting::groupRows", &["groupBy puts every row"]),
        (
            "App\\Waiting::queueExtractionJobs",
            &["count() was positive"],
        ),
    ];
    let (directory, report) = sources_project(
        "gate_waiting_markers",
        &[(
            "app/Waiting.php",
            WAITING,
            &marked_loops(WAITING, &functions),
        )],
    );
    let output = gate(
        &directory,
        &report,
        &["--files", "app/Waiting.php", "--format", "json"],
    );
    assert_eq!(output.status.code(), Some(0), "{}", stdout(&output));
    let result = json(&output);
    for (key, reasons) in functions {
        let found = function(&result, key);
        let acknowledged: Vec<&str> = found["loops_non_empty"]
            .as_array()
            .unwrap()
            .iter()
            .map(|known| {
                assert_eq!(known["because"]["by"], "marker", "{key}");
                return known["because"]["reason"].as_str().unwrap();
            })
            .collect();
        assert_eq!(acknowledged.len(), reasons.len(), "{key}");
        for (reason, prefix) in acknowledged.iter().zip(reasons) {
            assert!(reason.starts_with(prefix), "{key}: {reason}");
        }
        assert_eq!(found["stray_markers"], serde_json::json!([]), "{key}");
    }
}
