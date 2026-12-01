#[cfg(test)]
#[path = "support/runtime.rs"]
mod runtime;

#[cfg(test)]
mod serve_cli {
    use std::fs;
    use std::path::{Path, PathBuf};
    use std::process::{Child, Command, Output, Stdio};
    use std::time::{Duration, Instant};

    use super::runtime::runtime_directory;

    const BINARY: &str = env!("CARGO_BIN_EXE_opcov");
    const STARTUP: Duration = Duration::from_mins(2);
    const POLL: Duration = Duration::from_millis(50);
    const REQUEST: &str = "method App\\Services\\Report::render";
    const PROJECT: &str = "project";
    const ROUTED: &str = "routes";
    const SCRIPTS: &str = "scripts";
    const TESTING: &str = "testing_edges";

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

    fn workspace(name: &str, fixture: &str) -> (PathBuf, PathBuf) {
        let base = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("serve-{name}"));
        if base.exists() {
            fs::remove_dir_all(&base).unwrap();
        }
        let root = base.join("project");
        let runtime = runtime_directory(name);
        let fixture = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../opcov-php/tests/fixtures")
            .join(fixture);
        copy(&fixture, &root);
        return (root, runtime);
    }

    fn opcov(runtime: &Path, arguments: &[&str]) -> Output {
        return Command::new(BINARY)
            .env("XDG_RUNTIME_DIR", runtime)
            .args(arguments)
            .output()
            .unwrap();
    }

    fn consumers(runtime: &Path, root: &Path, extra: &[&str]) -> serde_json::Value {
        let root = root.to_str().unwrap();
        let mut arguments = vec![
            "consumers",
            "--root",
            root,
            "--target",
            REQUEST,
            "--format",
            "json",
        ];
        arguments.extend_from_slice(extra);
        let output = opcov(runtime, &arguments);
        assert!(
            output.status.success(),
            "{}",
            String::from_utf8_lossy(&output.stderr)
        );
        return serde_json::from_slice(&output.stdout).unwrap();
    }

    fn without_origin(mut value: serde_json::Value) -> serde_json::Value {
        let object = value.as_object_mut().unwrap();
        object.remove("served");
        object.remove("analysed");
        return value;
    }

    fn start(runtime: &Path, root: &Path, log: Stdio) -> Server {
        let mut server = Command::new(BINARY)
            .env("XDG_RUNTIME_DIR", runtime)
            .args(["serve", "--root", root.to_str().unwrap()])
            .stdout(Stdio::null())
            .stderr(log)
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

    #[test]
    fn a_running_server_answers_like_a_search_in_process_and_follows_edits() {
        let (root, runtime) = workspace("edits", PROJECT);
        let mut running = start(&runtime, &root, Stdio::null());
        let served = consumers(&runtime, &root, &[]);
        assert_eq!(served["served"], true, "the server answers");
        assert_eq!(
            without_origin(served),
            without_origin(consumers(&runtime, &root, &["--no-serve"]))
        );

        let edited = root.join("app/Uses/Receivers.php");
        let source = fs::read_to_string(&edited).unwrap();
        fs::write(
            &edited,
            source.replacen(
                "        $report->render();\n",
                "\n\n        $report->render();\n",
                1,
            ),
        )
        .unwrap();
        let after = consumers(&runtime, &root, &[]);
        assert_eq!(after["served"], true);
        assert_eq!(
            without_origin(after),
            without_origin(consumers(&runtime, &root, &["--no-serve"])),
            "the edit is seen"
        );

        let stop = opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert_eq!(
            String::from_utf8_lossy(&stop.stdout),
            "opcov serve stopped\n"
        );
        assert!(running.0.wait().unwrap().success());
        assert_eq!(
            consumers(&runtime, &root, &[])["served"],
            false,
            "without a server the search runs in process"
        );
        fs::remove_dir_all(&runtime).unwrap();
    }

    fn wait_for(log: &Path, text: &str) {
        let started = Instant::now();
        while !fs::read_to_string(log).unwrap_or_default().contains(text) {
            assert!(
                started.elapsed() < STARTUP,
                "opcov serve never logged {text}"
            );
            std::thread::sleep(POLL);
        }
    }

    fn ledger(runtime: &Path, root: &Path, extra: &[&str]) -> Output {
        let mut arguments = vec![
            "consumers",
            "--root",
            root.to_str().unwrap(),
            "--target",
            "method App\\Services\\Ledger::record",
        ];
        arguments.extend_from_slice(extra);
        let output = opcov(runtime, &arguments);
        assert!(
            output.status.success(),
            "{}",
            String::from_utf8_lossy(&output.stderr)
        );
        return output;
    }

    #[test]
    fn unresolved_loads_have_their_own_section_and_the_server_watches_script_directories() {
        let (root, runtime) = workspace("scripts", SCRIPTS);
        let text = String::from_utf8(ledger(&runtime, &root, &["--no-serve"]).stdout).unwrap();
        assert!(
            text.contains(
                "loads opcov cannot follow, so the files they load are not searched:\n  routes/api.php\tline 8 loads a file whose path opcov cannot evaluate"
            ),
            "{text}"
        );
        assert!(
            !text.contains("the analyzer could not type them"),
            "unresolved loads are not analysis failures: {text}"
        );
        let in_process: serde_json::Value = serde_json::from_slice(
            &ledger(&runtime, &root, &["--no-serve", "--format", "json"]).stdout,
        )
        .unwrap();
        assert_eq!(
            in_process["unresolved"][1]["path"], "routes/web.php",
            "{in_process}"
        );
        let log = root.with_file_name("serve.log");
        let mut running = start(
            &runtime,
            &root,
            Stdio::from(fs::File::create(&log).unwrap()),
        );
        wait_for(&log, "analysed");
        let served: serde_json::Value =
            serde_json::from_slice(&ledger(&runtime, &root, &["--format", "json"]).stdout).unwrap();
        assert_eq!(served["served"], true);
        assert_eq!(without_origin(served), without_origin(in_process));
        fs::write(
            root.join("routes/modules/gamma.php"),
            "<?php\n\nApp\\Services\\Ledger::record('gamma');\n",
        )
        .unwrap();
        wait_for(&log, "rebuilt the index");
        let after = String::from_utf8(ledger(&runtime, &root, &[]).stdout).unwrap();
        assert!(after.contains("routes/modules/gamma.php:3-3"), "{after}");
        opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert!(running.0.wait().unwrap().success());
        fs::remove_dir_all(&runtime).unwrap();
    }

    #[test]
    fn reading_or_touching_files_through_a_linked_root_neither_rebuilds_nor_updates_the_index() {
        let (project, runtime) = workspace("reads", PROJECT);
        let root = project.with_file_name("linked");
        std::os::unix::fs::symlink(&project, &root).unwrap();
        let log = project.with_file_name("serve.log");
        let mut running = start(
            &runtime,
            &root,
            Stdio::from(fs::File::create(&log).unwrap()),
        );
        wait_for(&log, "analysed");
        for path in [
            "composer.json",
            "vendor/composer/autoload_psr4.php",
            "app/Uses/Receivers.php",
        ] {
            fs::read(root.join(path)).unwrap();
        }
        fs::File::options()
            .write(true)
            .open(root.join("composer.json"))
            .unwrap()
            .set_modified(std::time::SystemTime::now())
            .unwrap();
        assert_eq!(consumers(&runtime, &root, &[])["served"], true);
        std::thread::sleep(Duration::from_secs(1));
        let logged = fs::read_to_string(&log).unwrap();
        assert!(
            !logged.contains("rebuilt") && !logged.contains("updated"),
            "{logged}"
        );
        opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert!(running.0.wait().unwrap().success());
        fs::remove_dir_all(&runtime).unwrap();
    }

    #[test]
    fn a_running_server_describes_a_change_like_a_graph_in_process() {
        let (root, runtime) = workspace("graph", PROJECT);
        let log = root.parent().unwrap().join("serve.log");
        let mut running = start(
            &runtime,
            &root,
            Stdio::from(fs::File::create(&log).unwrap()),
        );
        wait_for(&log, "analysed");
        let report = root.join("app/Services/Report.php");
        let source = fs::read_to_string(&report).unwrap();
        let lines: Vec<&str> = source.lines().collect();
        assert_eq!(
            lines[21], "        return '';",
            "the fixture's render returns on line 22"
        );
        fs::write(
            &report,
            source.replacen("        return '';", "        return 'served';", 1),
        )
        .unwrap();
        let diff = root.parent().unwrap().join("render.diff");
        fs::write(
            &diff,
            "--- a/app/Services/Report.php\n+++ b/app/Services/Report.php\n@@ -22 +22 @@\n-        return '';\n+        return 'served';\n",
        )
        .unwrap();
        let graph = |extra: &[&str]| {
            let mut arguments = vec![
                "graph",
                "--root",
                root.to_str().unwrap(),
                "--diff",
                diff.to_str().unwrap(),
            ];
            arguments.extend_from_slice(extra);
            let output = opcov(&runtime, &arguments);
            assert!(
                output.status.success(),
                "{}",
                String::from_utf8_lossy(&output.stderr)
            );
            return output.stdout;
        };
        let served = graph(&[]);
        wait_for(&log, "described a change");
        assert_eq!(
            String::from_utf8(served).unwrap(),
            String::from_utf8(graph(&["--no-serve"])).unwrap(),
            "the server's warm head index describes the change as a fresh one does"
        );
        opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert!(running.0.wait().unwrap().success());
        fs::remove_dir_all(&runtime).unwrap();
    }

    #[test]
    fn a_running_server_lists_the_routes_that_enter_each_consumer_like_a_search_in_process() {
        let (root, runtime) = workspace("routes", ROUTED);
        let routes = root.join("routes.json");
        let mut running = start(&runtime, &root, Stdio::null());
        let search = |extra: &[&str]| {
            let mut arguments = vec![
                "consumers",
                "--root",
                root.to_str().unwrap(),
                "--target",
                "method App\\Services\\Audit::record",
                "--routes",
                routes.to_str().unwrap(),
            ];
            arguments.extend_from_slice(extra);
            let output = opcov(&runtime, &arguments);
            assert!(
                output.status.success(),
                "{}",
                String::from_utf8_lossy(&output.stderr)
            );
            return output.stdout;
        };
        let served: serde_json::Value =
            serde_json::from_slice(&search(&["--format", "json"])).unwrap();
        assert_eq!(served["served"], true, "the server answers");
        let entered: Vec<String> = served["routes"]
            .as_array()
            .unwrap()
            .iter()
            .flat_map(|entered| {
                let member = entered["member"].as_str().unwrap();
                return entered["routes"]
                    .as_array()
                    .unwrap()
                    .iter()
                    .map(move |route| {
                        return format!(
                            "{member} {} {} as {} {}",
                            route["methods"][0].as_str().unwrap(),
                            route["uri"].as_str().unwrap(),
                            route["as"].as_str().unwrap(),
                            route["parameters"]
                        );
                    });
            })
            .collect();
        assert_eq!(
            entered,
            [
                "method App\\Http\\Controllers\\PostController::update PUT posts/{post} as action null",
                "method App\\Http\\Middleware\\Authenticate::terminate GET posts/{post} as middleware []",
                "method App\\Http\\Middleware\\Authenticate::terminate PUT posts/{post} as middleware [\"sanctum\"]",
            ],
            "the action that records and the middleware that records when it terminates are entered by their routes"
        );
        assert_eq!(
            without_origin(served),
            without_origin(
                serde_json::from_slice(&search(&["--format", "json", "--no-serve"])).unwrap()
            ),
            "the server reads the route table as a search in process does"
        );
        let text = String::from_utf8(search(&["--no-serve"])).unwrap();
        assert!(
            text.contains(
                "entered by routes:\n  method App\\Http\\Controllers\\PostController::update\tPUT posts/{post} (action)\n  method App\\Http\\Middleware\\Authenticate::terminate\tGET|HEAD posts/{post} (middleware)\n  method App\\Http\\Middleware\\Authenticate::terminate\tPUT posts/{post} (middleware with sanctum)\n"
            ),
            "{text}"
        );
        opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert!(running.0.wait().unwrap().success());
        fs::remove_dir_all(&runtime).unwrap();
    }

    fn routed_consumers(runtime: &Path, root: &Path, extra: &[&str]) -> serde_json::Value {
        let mut arguments = vec![
            "consumers",
            "--root",
            root.to_str().unwrap(),
            "--target",
            "method App\\Http\\Controllers\\OrderController::index",
            "--format",
            "json",
        ];
        arguments.extend_from_slice(extra);
        let output = opcov(runtime, &arguments);
        assert!(
            output.status.success(),
            "{}",
            String::from_utf8_lossy(&output.stderr)
        );
        return serde_json::from_slice(&output.stdout).unwrap();
    }

    fn testing_workspace(name: &str) -> (PathBuf, PathBuf) {
        let (root, runtime) = workspace(name, TESTING);
        let manifest = root.join("composer.json");
        let composer = fs::read_to_string(&manifest).unwrap();
        fs::write(
            &manifest,
            composer.replace(
                "\"App\\\\\": \"app/\"",
                "\"App\\\\\": \"app/\",\n            \"Tests\\\\\": \"tests/\"",
            ),
        )
        .unwrap();
        return (root, runtime);
    }

    fn consumer_lines(answer: &serde_json::Value) -> Vec<String> {
        return answer["consumers"]
            .as_array()
            .unwrap()
            .iter()
            .map(|consumer| return consumer.to_string())
            .collect();
    }

    #[test]
    fn a_server_reads_the_route_table_a_query_or_its_start_names_like_a_search_in_process() {
        let (root, runtime) = testing_workspace("testing-routes");
        let routes = root.join("routes.json");
        let routes = routes.to_str().unwrap();
        let in_process = routed_consumers(&runtime, &root, &["--routes", routes, "--no-serve"]);
        let scripted = routed_consumers(&runtime, &root, &["--no-serve"]);
        assert_ne!(
            consumer_lines(&in_process),
            consumer_lines(&scripted),
            "the listed routes name no route orders.index, so the test that requests it reaches the action only through the scripts"
        );
        let mut queried = start(&runtime, &root, Stdio::null());
        let served = routed_consumers(&runtime, &root, &["--routes", routes]);
        assert_eq!(served["served"], true, "the server answers");
        assert_eq!(without_origin(served), without_origin(in_process.clone()));
        opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert!(queried.0.wait().unwrap().success());

        let mut started = Command::new(BINARY)
            .env("XDG_RUNTIME_DIR", &runtime)
            .args([
                "serve",
                "--root",
                root.to_str().unwrap(),
                "--routes",
                routes,
            ])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .unwrap();
        let waiting = Instant::now();
        while fs::read_dir(&runtime).unwrap().next().is_none() {
            assert!(waiting.elapsed() < STARTUP, "opcov serve did not listen");
            std::thread::sleep(POLL);
        }
        let served = routed_consumers(&runtime, &root, &[]);
        assert_eq!(served["served"], true, "the server answers");
        assert_eq!(consumer_lines(&served), consumer_lines(&in_process));
        opcov(
            &runtime,
            &["serve", "--root", root.to_str().unwrap(), "--stop"],
        );
        assert!(started.wait().unwrap().success());
        fs::remove_dir_all(&runtime).unwrap();
    }

    #[test]
    fn a_search_in_process_reuses_its_index_cache_and_rebuilds_a_corrupt_one() {
        let (root, runtime) = workspace("cache", PROJECT);
        let cache = root.join(".opcov/index.cache");
        let cold = consumers(&runtime, &root, &["--no-serve"]);
        let written = fs::read(&cache).unwrap();
        let modified = fs::metadata(&cache).unwrap().modified().unwrap();
        assert_eq!(
            consumers(&runtime, &root, &["--no-serve"]),
            cold,
            "a search from the cache answers like one without it"
        );
        assert_eq!(
            fs::metadata(&cache).unwrap().modified().unwrap(),
            modified,
            "a search from an unchanged cache does not rewrite it"
        );
        assert_eq!(fs::read(&cache).unwrap(), written);

        fs::write(&cache, b"not an index cache").unwrap();
        let rebuilt = opcov(
            &runtime,
            &[
                "consumers",
                "--root",
                root.to_str().unwrap(),
                "--target",
                REQUEST,
                "--format",
                "json",
                "--no-serve",
            ],
        );
        assert!(rebuilt.status.success());
        assert!(
            String::from_utf8_lossy(&rebuilt.stderr).contains("rebuilding the index cache"),
            "{}",
            String::from_utf8_lossy(&rebuilt.stderr)
        );
        assert_eq!(
            serde_json::from_slice::<serde_json::Value>(&rebuilt.stdout).unwrap(),
            cold
        );
        let replaced = fs::read(&cache).unwrap();
        assert!(
            replaced == written,
            "a cache rebuilt in another process has the same bytes"
        );
        assert_eq!(consumers(&runtime, &root, &["--no-serve"]), cold);
        assert_eq!(
            fs::read(&cache).unwrap(),
            replaced,
            "the replaced cache is read back"
        );
        fs::remove_dir_all(&runtime).unwrap();
    }
}
