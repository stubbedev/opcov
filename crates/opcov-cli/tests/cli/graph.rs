use std::fs;
use std::path::{Path, PathBuf};
use std::process::Output;

use serde_json::Value;

use super::fixture::{
    Extras, fixture_source, report, run, sha256, stderr, stdout, unified, workspace,
};

const REPORT: &str = "app/Services/Report.php";
const RECEIVERS: &str = "app/Uses/Receivers.php";
const LOOKALIKE: &str = "app/Uses/Lookalike.php";
const CALENDAR: &str = "app/Services/Calendar.php";
const CALENDAR_SOURCE: &str = "<?php\n\nnamespace App\\Services;\n\nclass Calendar\n{\n    public function today(Report $report): string\n    {\n        return $report->summary();\n    }\n}\n";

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

fn php_project(name: &str) -> PathBuf {
    let root = workspace(name);
    copy(
        &Path::new(env!("CARGO_MANIFEST_DIR")).join("../opcov-php/tests/fixtures/project"),
        &root,
    );
    return root;
}

fn replaced(source: &str, from: &str, to: &str) -> String {
    assert!(source.contains(from), "the source holds {from:?}");
    return source.replacen(from, to, 1);
}

fn change(root: &Path, path: &str, new: Option<&str>) -> String {
    let target = root.join(path);
    let old = fs::read_to_string(&target).ok();
    match new {
        Some(new) => fs::write(&target, new).unwrap(),
        None => fs::remove_file(&target).unwrap(),
    }
    return unified(path, old.as_deref(), new);
}

fn branch(root: &Path) -> PathBuf {
    let report = fs::read_to_string(root.join(REPORT)).unwrap();
    let report = replaced(&report, "    public const LIMIT = 10;\n\n", "");
    let report = replaced(
        &report,
        "    public function render(): string\n    {\n        return '';\n    }\n}\n",
        "    public function render(): string\n    {\n        return $this->summary();\n    }\n\n    public function summary(): string\n    {\n        return 'summary';\n    }\n}\n",
    );
    let receivers = replaced(
        &fs::read_to_string(root.join(RECEIVERS)).unwrap(),
        "echo Report::LIMIT, $report->title;",
        "echo $report->summary(), $report->title;",
    );
    let diff = [
        change(root, REPORT, Some(&report)),
        change(root, RECEIVERS, Some(&receivers)),
        change(root, LOOKALIKE, None),
        change(root, CALENDAR, Some(CALENDAR_SOURCE)),
    ]
    .concat();
    let patch = root.join("branch.diff");
    fs::write(&patch, diff).unwrap();
    return patch;
}

fn graph(root: &Path, patch: &Path) -> Output {
    return run(&[
        "graph",
        "--root",
        root.to_str().unwrap(),
        "--diff",
        patch.to_str().unwrap(),
    ]);
}

fn json(output: &Output) -> Value {
    assert!(output.status.success(), "{}", stderr(output));
    return serde_json::from_str(&stdout(output)).unwrap();
}

fn place(location: &Value) -> String {
    if location.is_null() {
        return "-".to_owned();
    }
    return format!("{}-{}", location["first"], location["last"]);
}

fn lines(sites: &Value) -> String {
    return sites
        .as_array()
        .unwrap()
        .iter()
        .map(|site| return site["line"].to_string())
        .collect::<Vec<_>>()
        .join(",");
}

fn described(graph: &Value) -> Vec<String> {
    let nodes = graph["nodes"].as_array().unwrap().iter().map(|node| {
        return format!(
            "{} {} {} | {} | {}",
            node["depth"],
            node["change"].as_str().unwrap(),
            node["id"].as_str().unwrap(),
            place(&node["base"]),
            place(&node["head"]),
        );
    });
    let edges = graph["edges"].as_array().unwrap().iter().map(|edge| {
        return format!(
            "{} {} -> {} | {} | {}",
            edge["change"].as_str().unwrap(),
            edge["from"].as_str().unwrap(),
            edge["to"].as_str().unwrap(),
            lines(&edge["base"]),
            lines(&edge["head"]),
        );
    });
    return nodes.chain(edges).collect();
}

#[test]
fn a_branch_is_described_from_both_sides_of_its_diff() {
    let root = php_project("graph-branch");
    let patch = branch(&root);
    assert_eq!(
        described(&json(&graph(&root, &patch))),
        [
            "0 added method App\\Services\\Calendar::today | - | 7-10",
            "0 formatting_changed method App\\Services\\Report::__construct | 16-18 | 14-16",
            "0 body_changed method App\\Services\\Report::render | 20-23 | 18-21",
            "0 added method App\\Services\\Report::summary | - | 23-26",
            "0 removed method App\\Uses\\Lookalike::run | 9-14 | -",
            "0 body_changed method App\\Uses\\Receivers::run | 13-24 | 13-24",
            "0 removed constant App\\Services\\Report::LIMIT | 12-12 | -",
            "0 formatting_changed property App\\Services\\Report::title | 14-14 | 12-12",
            "added method App\\Services\\Calendar::today -> method App\\Services\\Report::summary |  | 9",
            "added method App\\Services\\Report::render -> method App\\Services\\Report::summary |  | 20",
            "kept method App\\Uses\\Receivers::run -> method App\\Services\\Report::__construct | 22 | 22",
            "kept method App\\Uses\\Receivers::run -> method App\\Services\\Report::render | 15,16,17,19 | 15,16,17,19",
            "added method App\\Uses\\Receivers::run -> method App\\Services\\Report::summary |  | 23",
            "removed method App\\Uses\\Receivers::run -> constant App\\Services\\Report::LIMIT | 23 | ",
            "kept method App\\Uses\\Receivers::run -> property App\\Services\\Report::title | 23 | 23",
        ],
        "the diff's one hunk in Report.php replaces lines 12-23, so title and __construct are touched and move with the same tokens; \
         the deleted Lookalike.php removes its method, the created Calendar.php adds its own, and the removed LIMIT keeps its base caller"
    );
}

#[test]
fn the_base_index_is_not_written_to_the_projects_cache() {
    let root = php_project("graph-cache");
    let patch = branch(&root);
    json(&graph(&root, &patch));
    let cache = root.join(".opcov/index.cache");
    let written = fs::read(&cache).unwrap();
    let consumers = run(&[
        "consumers",
        "--root",
        root.to_str().unwrap(),
        "--target",
        "method App\\Services\\Report::render",
        "--no-serve",
    ]);
    assert!(consumers.status.success(), "{}", stderr(&consumers));
    assert_eq!(
        fs::read(&cache).unwrap(),
        written,
        "the cache holds the head's scans, so a search of the head reuses it unchanged"
    );
}

#[test]
fn a_working_tree_that_is_not_the_diffs_head_fails() {
    let root = php_project("graph-stale");
    let patch = branch(&root);
    fs::write(root.join(REPORT), "<?php\n").unwrap();
    let output = graph(&root, &patch);
    assert!(!output.status.success(), "{}", stdout(&output));
    assert!(
        stderr(&output)
            .contains("cannot rebuild the base version of app/Services/Report.php from the diff"),
        "{}",
        stderr(&output)
    );
}

#[test]
fn a_binary_php_change_fails() {
    let root = php_project("graph-binary");
    let patch = root.join("binary.diff");
    fs::write(
        &patch,
        "diff --git a/app/Services/Clock.php b/app/Services/Clock.php\nindex 1111111..2222222 100644\nBinary files a/app/Services/Clock.php and b/app/Services/Clock.php differ\n",
    )
    .unwrap();
    let output = graph(&root, &patch);
    assert!(!output.status.success(), "{}", stdout(&output));
    assert!(
        stderr(&output).contains("cannot rebuild the base version of app/Services/Clock.php: the diff shows a binary change"),
        "{}",
        stderr(&output)
    );
}

#[test]
fn a_route_table_that_is_not_route_list_json_fails() {
    let root = php_project("graph-routes");
    let patch = branch(&root);
    let routes = root.join("routes.json");
    fs::write(&routes, "{\"routes\": []}").unwrap();
    let output = run(&[
        "graph",
        "--root",
        root.to_str().unwrap(),
        "--diff",
        patch.to_str().unwrap(),
        "--routes",
        routes.to_str().unwrap(),
    ]);
    assert!(!output.status.success(), "{}", stdout(&output));
    assert!(
        stderr(&output).contains(&format!(
            "cannot read the routes {}: the routes are not the JSON array `php artisan route:list --json` writes",
            routes.display()
        )),
        "{}",
        stderr(&output)
    );
}

#[test]
fn indexing_the_tests_leaves_the_projects_cache_to_the_head_sources() {
    let root = php_project("graph-tests-cache");
    let patch = branch(&root);
    json(&graph(&root, &patch));
    let cache = root.join(".opcov/index.cache");
    let written = fs::read(&cache).unwrap();
    let output = run(&[
        "graph",
        "--root",
        root.to_str().unwrap(),
        "--diff",
        patch.to_str().unwrap(),
        "--tests",
    ]);
    json(&output);
    assert_eq!(
        fs::read(&cache).unwrap(),
        written,
        "a graph with the tests reads the cache but leaves it as a search of the head would"
    );
}

const FOO: &str = "app/Foo.php";
const FOO_CALLER: &str = "app/Uses/FooCaller.php";
const FOO_CALLER_SOURCE: &str = "<?php\n\nnamespace App\\Uses;\n\nuse App\\Foo;\n\nfinal class FooCaller\n{\n    public function run(Foo $foo): string\n    {\n        return $foo->bar(null, null);\n    }\n}\n";

fn covered_branch(name: &str, recorded: &[u8]) -> (PathBuf, PathBuf, PathBuf) {
    let root = php_project(name);
    let base = fs::read_to_string(fixture_source()).unwrap();
    fs::write(root.join(FOO), &base).unwrap();
    fs::write(root.join(FOO_CALLER), FOO_CALLER_SOURCE).unwrap();
    let baseline = root.join("baseline.json");
    fs::write(
        &baseline,
        report(root.to_str().unwrap(), &sha256(recorded), Extras::default()),
    )
    .unwrap();
    let head = replaced(
        &base,
        "        return $label;\n    }\n\n    public function baz",
        "        return $label . '!';\n    }\n\n    public function baz",
    );
    let patch = root.join("branch.diff");
    fs::write(&patch, change(&root, FOO, Some(&head))).unwrap();
    return (root, patch, baseline);
}

fn graph_with_report(root: &Path, patch: &Path, baseline: &Path) -> Output {
    return run(&[
        "graph",
        "--root",
        root.to_str().unwrap(),
        "--diff",
        patch.to_str().unwrap(),
        "--report",
        baseline.to_str().unwrap(),
    ]);
}

#[test]
fn a_baseline_report_gives_each_base_member_its_coverage_and_tests() {
    let base = fs::read(fixture_source()).unwrap();
    let (root, patch, baseline) = covered_branch("graph-coverage", &base);
    let graph = json(&graph_with_report(&root, &patch, &baseline));
    let coverage: Vec<String> = graph["nodes"]
        .as_array()
        .unwrap()
        .iter()
        .map(|node| return format!("{} {}", node["id"].as_str().unwrap(), node["coverage"]))
        .collect();
    assert_eq!(
        (coverage, graph["risks"]["untested"].to_string()),
        (
            vec![
                r#"method App\Foo::bar {"state":"measured","lines":{"covered":6,"total":6},"outcomes":{"covered":5,"total":6},"tests":["T\\A::one","T\\B::two"]}"#.to_owned(),
                r#"method App\Uses\FooCaller::run {"state":"never_loaded"}"#.to_owned(),
            ],
            r#"["method App\\Uses\\FooCaller::run"]"#.to_owned()
        ),
        "bar's base lines all ran, under both tests, and all but its loop's exit outcome; the caller's file never loaded in the baseline run"
    );
}

#[test]
fn a_baseline_of_another_base_is_refused() {
    let (root, patch, baseline) = covered_branch("graph-coverage-stale", b"<?php\n");
    let output = graph_with_report(&root, &patch, &baseline);
    assert!(!output.status.success(), "{}", stdout(&output));
    assert!(
        stderr(&output).contains("was not built from the diff's base")
            && stderr(&output).contains("app/Foo.php: the diff's base has sha256"),
        "{}",
        stderr(&output)
    );
}

#[test]
fn the_markdown_format_summarises_the_graph_for_a_pull_request() {
    let root = php_project("graph-markdown");
    let patch = branch(&root);
    let output = run(&[
        "graph",
        "--root",
        root.to_str().unwrap(),
        "--diff",
        patch.to_str().unwrap(),
        "--format",
        "markdown",
    ]);
    assert!(output.status.success(), "{}", stderr(&output));
    assert_eq!(
        stdout(&output),
        "## Change review\n\n\
         8 changed members (2 added, 2 body changed, 2 formatting only, 2 removed); 0 unchanged members and scripts use them within depth 2.\n\n\
         ### Risks\n\n\
         #### Uses opcov could not type (1)\n\n\
         Their receiver's type or member's name is unknown, so these uses of a changed member's name are no consumers.\n\n\
         - `app/Uses/Receivers.php:21` in `method App\\Uses\\Receivers::run` uses `method App\\Services\\Report::render`: the receiver's type is unknown\n\n\
         ### Changed members, by impact\n\n\
         | Member | Change | Callers (proven) | Entry points |\n\
         | --- | --- | --- | --- |\n\
         | `method App\\Services\\Report::summary` | added | 3 (3) | 0 |\n\
         | `method App\\Services\\Report::__construct` | formatting only | 1 (1) | 0 |\n\
         | `method App\\Services\\Report::render` | body changed | 1 (1) | 0 |\n\
         | `constant App\\Services\\Report::LIMIT` | removed | 1 (1) | 0 |\n\
         | `property App\\Services\\Report::title` | formatting only | 1 (1) | 0 |\n\
         | `method App\\Services\\Calendar::today` | added | 0 (0) | 0 |\n\
         | `method App\\Uses\\Lookalike::run` | removed | 0 (0) | 0 |\n\
         | `method App\\Uses\\Receivers::run` | body changed | 0 (0) | 0 |\n\n",
        "the members are ranked by entry points, then proven and all callers; no report leaves out the coverage columns"
    );
}

fn git(root: &Path, arguments: &[&str]) {
    let output = std::process::Command::new("git")
        .arg("-C")
        .arg(root)
        .args([
            "-c",
            "user.name=opcov",
            "-c",
            "user.email=opcov@example.invalid",
            "-c",
            "commit.gpgsign=false",
        ])
        .args(arguments)
        .output()
        .unwrap();
    assert!(
        output.status.success(),
        "git {arguments:?}: {}",
        String::from_utf8_lossy(&output.stderr)
    );
}

fn graph_with(root: &Path, arguments: &[&str]) -> Vec<u8> {
    let mut all = vec!["graph", "--root", root.to_str().unwrap(), "--no-serve"];
    all.extend_from_slice(arguments);
    let output = run(&all);
    assert!(output.status.success(), "{}", stderr(&output));
    return output.stdout;
}

#[test]
#[expect(
    clippy::literal_string_with_formatting_args,
    reason = "the link template's placeholders look like format arguments but opcov fills them in"
)]
fn revisions_are_read_from_git_without_a_checkout() {
    let root = php_project("graph-revisions");
    git(&root, &["init", "-q", "-b", "main"]);
    git(&root, &["add", "-A"]);
    git(&root, &["commit", "-q", "-m", "base"]);
    git(&root, &["checkout", "-q", "-b", "feature"]);
    fs::remove_file(branch(&root)).unwrap();
    git(&root, &["add", "-A"]);
    git(&root, &["commit", "-q", "-m", "feature"]);
    let diffed = std::process::Command::new("git")
        .arg("-C")
        .arg(&root)
        .args(["diff", "main", "feature"])
        .output()
        .unwrap();
    assert!(diffed.status.success());
    let patch = root.parent().unwrap().join("graph-revisions.diff");
    fs::write(&patch, &diffed.stdout).unwrap();
    let reference = graph_with(&root, &["--diff", patch.to_str().unwrap()]);
    assert_eq!(
        String::from_utf8(graph_with(&root, &["--base", "main"])).unwrap(),
        String::from_utf8(reference.clone()).unwrap(),
        "--base alone diffs the merge base against the working tree"
    );
    git(&root, &["checkout", "-q", "main"]);
    fs::write(
        root.join("app/Services/Noise.php"),
        "<?php\n\nnamespace App\\Services;\n\nfinal class Noise\n{\n}\n",
    )
    .unwrap();
    let receivers = fs::read_to_string(root.join(RECEIVERS)).unwrap();
    fs::write(root.join(RECEIVERS), format!("{receivers}\n")).unwrap();
    assert_eq!(
        String::from_utf8(graph_with(&root, &["--base", "main", "--head", "feature"])).unwrap(),
        String::from_utf8(reference).unwrap(),
        "the head comes from git, not from the working tree checked out at main with an untracked file and an edit"
    );
    let commit = |revision: &str| {
        let output = std::process::Command::new("git")
            .arg("-C")
            .arg(&root)
            .args(["rev-parse", revision])
            .output()
            .unwrap();
        return String::from_utf8(output.stdout).unwrap().trim().to_owned();
    };
    let markdown = String::from_utf8(graph_with(
        &root,
        &[
            "--base",
            "main",
            "--head",
            "feature",
            "--format",
            "markdown",
            "--link-template",
            "https://example.invalid/blob/{commit}/{path}#L{first}-L{last}",
        ],
    ))
    .unwrap();
    let (main, feature) = (commit("main"), commit("feature"));
    for expected in [
        format!(
            "[`method App\\Services\\Report::summary`](https://example.invalid/blob/{feature}/app/Services/Report.php#L23-L26)"
        ),
        format!(
            "[`method App\\Uses\\Lookalike::run`](https://example.invalid/blob/{main}/app/Uses/Lookalike.php#L9-L14)"
        ),
    ] {
        assert!(markdown.contains(&expected), "{expected} in {markdown}");
    }
}

#[test]
fn a_use_on_an_unknown_receiver_is_listed_apart_and_left_out_of_the_files_to_gate() {
    let root = php_project("consumers-by-name");
    fs::write(
        root.join("app/Uses/Loose.php"),
        "<?php\n\nnamespace App\\Uses;\n\nfinal class Loose\n{\n    public function show(mixed $report): string\n    {\n        return $report->render();\n    }\n}\n",
    )
    .unwrap();
    let consumers = |format: &str| {
        return run(&[
            "consumers",
            "--root",
            root.to_str().unwrap(),
            "--target",
            "method App\\Services\\Report::render",
            "--path",
            "app/Uses/Loose.php",
            "--path",
            RECEIVERS,
            "--format",
            format,
            "--no-serve",
        ]);
    };
    let text = consumers("text");
    assert!(text.status.success(), "{}", stderr(&text));
    let listed: Vec<String> = stdout(&text)
        .lines()
        .filter(|line| return line.starts_with("  "))
        .map(str::to_owned)
        .collect();
    assert_eq!(
        listed,
        [
            "  app/Uses/Receivers.php:13-24\tmethod App\\Uses\\Receivers::run\t[depth 1] uses method App\\Services\\Report::render",
            "  app/Uses/Loose.php:9\tmethod App\\Uses\\Loose::show\tuses method App\\Services\\Report::render: the receiver's type is unknown",
            "  app/Uses/Receivers.php:21\tmethod App\\Uses\\Receivers::run\tuses method App\\Services\\Report::render: the receiver's type is unknown",
        ],
        "Receivers::run has typed receivers, so it is a consumer; a call on a mixed receiver, in Loose::show or in Receivers::run, is listed apart as an untyped use"
    );
    assert!(
        stdout(&text).contains("\nuses opcov could not type, so they are no consumers:\n"),
        "{}",
        stdout(&text)
    );
    let files = consumers("files");
    assert!(files.status.success(), "{}", stderr(&files));
    assert_eq!(
        (stdout(&files), stderr(&files)),
        (
            "app/Uses/Receivers.php:13-24\n".to_owned(),
            "consumers: left out 2 use(s) opcov could not type: their receiver's type or member's name is unknown, so they are no consumers (`opcov consumers` lists them under `uses opcov could not type`)\n".to_owned()
        ),
        "only typed consumers are handed to the gate, and the untyped uses left out are counted"
    );
}
