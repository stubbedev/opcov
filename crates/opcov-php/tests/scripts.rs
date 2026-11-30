#[cfg(test)]
mod scripts {
    use std::collections::BTreeMap;
    use std::path::{Path, PathBuf};

    use opcov_php::{
        Changed, FileChange, Graph, Index, Overlaid, Project, Refresh, Request, Resolution,
        Revision, RouteTable, ScanCache, Untyped,
    };

    const LEDGER_RECORD: &str = "method App\\Services\\Ledger::record";
    const WEB: &str = "routes/web.php";
    const BOOTSTRAP: &str = "bootstrap/app.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/scripts");
    }

    fn fixture(path: &str) -> String {
        return std::fs::read_to_string(root().join(path)).unwrap();
    }

    fn project(overlay: &[(&str, Option<&str>)]) -> Project {
        let overlay = overlay
            .iter()
            .map(|(path, contents)| {
                let overlaid = contents.map_or(Overlaid::Absent, |contents| {
                    return Overlaid::Contents(contents.as_bytes().to_vec());
                });
                return (PathBuf::from(path), overlaid);
            })
            .collect();
        return Project::open(&root()).unwrap().overlaid(overlay);
    }

    fn scripts(index: &Index, project: &Project) -> Vec<String> {
        let mut scripts: Vec<String> = index
            .scripts(project)
            .iter()
            .map(|path| {
                return path
                    .strip_prefix(project.root())
                    .unwrap()
                    .to_string_lossy()
                    .into_owned();
            })
            .collect();
        scripts.sort();
        return scripts;
    }

    fn uses(index: &Index, target: &str, within: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: vec![target.parse().unwrap()],
            within: within
                .iter()
                .map(|path| return (*path).to_owned())
                .collect(),
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return (format!("{}:{}", found.path, found.line), found.resolution))
            .collect();
    }

    fn typed(places: &[&str]) -> Vec<(String, Resolution)> {
        return places
            .iter()
            .map(|place| return ((*place).to_owned(), Resolution::Typed))
            .collect();
    }

    const LOADED: [&str; 17] = [
        "bootstrap/app.php",
        "bootstrap/providers.php",
        "config/app.php",
        "config/logging.php",
        "config/services/ledger.php",
        "modules/billing/late.php",
        "modules/billing/routes.php",
        "routes/api.php",
        "routes/channels.php",
        "routes/console.php",
        "routes/extra.php",
        "routes/helped.php",
        "routes/modules/alpha.php",
        "routes/modules/beta.php",
        "routes/then.php",
        "routes/web.php",
        "routes/web/nested.php",
    ];

    #[test]
    fn the_scripts_are_the_files_the_application_loads_and_no_others() {
        let project = project(&[]);
        let index = Index::build(&project).unwrap();
        assert_eq!(scripts(&index, &project), LOADED);
    }

    #[test]
    fn a_member_used_from_scripts_has_each_script_as_a_consumer() {
        let index = Index::build(&project(&[])).unwrap();
        assert_eq!(
            uses(&index, LEDGER_RECORD, &[]),
            typed(&[
                "modules/billing/late.php:5",
                "modules/billing/routes.php:5",
                "routes/extra.php:5",
                "routes/helped.php:5",
                "routes/modules/alpha.php:5",
                "routes/modules/beta.php:5",
                "routes/then.php:5",
                "routes/web.php:9",
            ])
        );
    }

    #[test]
    fn a_path_filter_searches_only_the_scripts_under_it() {
        let index = Index::build(&project(&[])).unwrap();
        assert_eq!(
            uses(&index, LEDGER_RECORD, &["routes/modules"]),
            typed(&["routes/modules/alpha.php:5", "routes/modules/beta.php:5"])
        );
    }

    #[test]
    fn route_actions_schedules_channels_and_exception_wiring_are_uses() {
        let index = Index::build(&project(&[])).unwrap();
        assert_eq!(
            uses(
                &index,
                "method App\\Http\\Controllers\\OrderController::show",
                &[]
            ),
            typed(&["routes/web/nested.php:6"])
        );
        assert_eq!(
            uses(
                &index,
                "method App\\Http\\Controllers\\OrderController::index",
                &[]
            ),
            typed(&["routes/api.php:6", "routes/web.php:8"])
        );
        assert_eq!(
            uses(&index, "method App\\Console\\Reporter::send", &[]),
            typed(&["routes/console.php:6"])
        );
        assert_eq!(
            uses(&index, "method App\\Services\\Ledger::owns", &[]),
            typed(&["routes/channels.php:6"])
        );
        assert_eq!(
            uses(&index, "method App\\Services\\Ledger::failure", &[]),
            typed(&["bootstrap/app.php:40"])
        );
    }

    #[test]
    fn a_file_loaded_through_a_path_opcov_cannot_evaluate_is_reported() {
        let index = Index::build(&project(&[])).unwrap();
        let request = Request {
            targets: vec![LEDGER_RECORD.parse().unwrap()],
            within: vec![WEB.to_owned()],
        };
        assert_eq!(
            index.uses(&request).untyped,
            vec![Untyped {
                path: WEB.to_owned(),
                error: "line 19 loads a file whose path opcov cannot evaluate, so the uses in that file are not searched".to_owned(),
            }]
        );
    }

    #[test]
    fn a_file_named_by_a_method_parameter_is_found_from_each_call() {
        let web = fixture(WEB).replace(
            "\\App\\Support\\Routes::register(__DIR__ . '/helped.php');",
            "",
        );
        let project = project(&[(WEB, Some(&web))]);
        let index = Index::build(&project).unwrap();
        assert!(
            !scripts(&index, &project).contains(&"routes/helped.php".to_owned()),
            "without the call, nothing loads the helped routes"
        );
        let request = Request {
            targets: vec![LEDGER_RECORD.parse().unwrap()],
            within: vec!["app/Support".to_owned()],
        };
        assert!(
            index.uses(&request).untyped.contains(&Untyped {
                path: "app/Support/Routes.php".to_owned(),
                error: "line 11 loads a file whose path opcov cannot evaluate, so the uses in that file are not searched".to_owned(),
            }),
            "a parameter no recorded call fills is reported where it loads"
        );
    }

    #[test]
    fn an_application_path_opcov_cannot_evaluate_is_reported() {
        let bootstrap = fixture(BOOTSTRAP).replace(
            "configure(basePath: dirname(__DIR__))",
            "configure(basePath: $_ENV['APP_BASE_PATH'])",
        );
        let index = Index::build(&project(&[(BOOTSTRAP, Some(&bootstrap))])).unwrap();
        let request = Request {
            targets: vec![LEDGER_RECORD.parse().unwrap()],
            within: vec![BOOTSTRAP.to_owned()],
        };
        assert!(
            index.uses(&request).untyped.contains(&Untyped {
                path: BOOTSTRAP.to_owned(),
                error: "line 16 sets an application path opcov cannot evaluate, so the scripts are found from Laravel's default paths".to_owned(),
            }),
            "the unevaluated base path is reported"
        );
    }

    #[test]
    fn the_configured_paths_move_the_config_and_provider_scripts() {
        let bootstrap = fixture(BOOTSTRAP)
            .replace(
                "->withExceptions(",
                "->withProviders([], withBootstrapProviders: false)\n    ->withExceptions(",
            )
            .replace(
                "    ->create();",
                "    ->create()\n    ->useConfigPath(base_path('settings'));",
            );
        let project = project(&[
            (BOOTSTRAP, Some(&bootstrap)),
            ("settings/queue.php", Some("<?php\n\nreturn [];\n")),
        ]);
        let index = Index::build(&project).unwrap();
        let found = scripts(&index, &project);
        assert!(
            found.contains(&"settings/queue.php".to_owned()),
            "the configured config path is indexed: {found:?}"
        );
        assert!(
            !found
                .iter()
                .any(|script| return script.starts_with("config/")
                    || script.ends_with("providers.php")),
            "neither the default config path nor the disabled provider list is indexed: {found:?}"
        );
    }

    #[test]
    fn the_base_side_finds_its_scripts_through_the_overlay() {
        let web = fixture(WEB).replace(
            "require __DIR__ . '/web/nested.php';",
            "require __DIR__ . '/legacy.php';",
        );
        let project = project(&[
            (WEB, Some(&web)),
            (
                "routes/legacy.php",
                Some("<?php\n\nApp\\Services\\Ledger::record('legacy');\n"),
            ),
            ("routes/modules/gamma.php", Some("<?php\n")),
            ("routes/modules/beta.php", None),
        ]);
        let index = Index::build(&project).unwrap();
        let found = scripts(&index, &project);
        for expected in ["routes/legacy.php", "routes/modules/gamma.php"] {
            assert!(
                found.contains(&expected.to_owned()),
                "{expected} is loaded on this side: {found:?}"
            );
        }
        for absent in ["routes/web/nested.php", "routes/modules/beta.php"] {
            assert!(
                !found.contains(&absent.to_owned()),
                "{absent} is not loaded on this side: {found:?}"
            );
        }
    }

    #[test]
    fn the_scan_cache_keeps_the_files_each_script_loads() {
        let project = project(&[]);
        let first = Index::build_cached(&project, ScanCache::new(b"scripts")).unwrap();
        let encoded = first.cache.encode().unwrap();
        let second =
            Index::build_cached(&project, ScanCache::decode(b"scripts", &encoded).unwrap())
                .unwrap();
        assert_eq!(second.parsed, 0, "every file comes from the cache");
        assert_eq!(scripts(&second.index, &project), LOADED);
    }

    fn refreshed(changes: &[(&str, Option<&str>)]) -> Refresh {
        let mut index = Index::build(&project(&[])).unwrap();
        let edited = project(changes);
        let paths: Vec<PathBuf> = changes
            .iter()
            .map(|(path, _)| return edited.root().join(path))
            .collect();
        let touched: Vec<&Path> = paths.iter().map(PathBuf::as_path).collect();
        return index.refresh(&edited, &touched).unwrap();
    }

    #[test]
    fn an_edit_inside_a_script_updates_the_index_in_place() {
        let web = fixture(WEB).replace("Ledger::record('web')", "Ledger::record('site')");
        assert_eq!(
            refreshed(&[(WEB, Some(&web))]),
            Refresh::Updated(vec![WEB.to_owned()])
        );
    }

    #[test]
    fn a_change_to_what_the_application_loads_rebuilds_the_index() {
        let web = fixture(WEB).replace("require $undecided;", "require __DIR__ . '/dead.php';");
        assert_eq!(
            refreshed(&[(WEB, Some(&web))]),
            Refresh::Rebuild(format!("{WEB} changed which files the application loads"))
        );
        assert_eq!(
            refreshed(&[("config/cache.php", Some("<?php\n\nreturn [];\n"))]),
            Refresh::Rebuild("config/cache.php is not an indexed project source".to_owned())
        );
        assert_eq!(
            refreshed(&[("routes/modules/gamma.php", Some("<?php\n"))]),
            Refresh::Rebuild(
                "routes/modules/gamma.php is not an indexed project source".to_owned()
            )
        );
        let base = fixture("app/Providers/BaseModule.php").replace("'/late.php'", "'/routes.php'");
        assert_eq!(
            refreshed(&[("app/Providers/BaseModule.php", Some(&base))]),
            Refresh::Rebuild(
                "app/Providers/BaseModule.php declares App\\Providers\\BaseModule, which names a file the application loads"
                    .to_owned()
            )
        );
        assert_eq!(
            refreshed(&[("routes/dead.php", Some("<?php\n"))]),
            Refresh::Unchanged
        );
    }

    fn entries(project: &Project, edited: &[&str]) -> BTreeMap<String, serde_json::Value> {
        let index = Index::build(project).unwrap();
        let changes: Vec<FileChange> = edited
            .iter()
            .map(|path| {
                return FileChange {
                    path: (*path).to_owned(),
                    changed: Changed::Whole,
                };
            })
            .collect();
        let revision = Revision {
            index: &index,
            changes: &changes,
        };
        let graph = serde_json::to_value(
            Graph::walk(revision, revision, &RouteTable::default(), &[], 1).unwrap(),
        )
        .unwrap();
        return graph["nodes"]
            .as_array()
            .unwrap()
            .iter()
            .filter(|node| return node["depth"] == 0)
            .map(|node| {
                return (
                    node["id"].as_str().unwrap().to_owned(),
                    node["entries"].clone(),
                );
            })
            .collect();
    }

    fn every_request(middleware: &str) -> serde_json::Value {
        return serde_json::json!([{"kind": "every_request", "middleware": middleware}]);
    }

    #[test]
    fn global_middleware_enters_every_request_and_group_middleware_does_not() {
        let middleware = ["Measure", "Prefixed", "Trim", "Removed", "WebOnly", "Maybe"]
            .map(|name| return format!("app/Http/Middleware/{name}.php"));
        let paths: Vec<&str> = middleware.iter().map(String::as_str).collect();
        let found = entries(&project(&[]), &paths);
        let measure = every_request("App\\Http\\Middleware\\Measure");
        let expected = BTreeMap::from([
            (
                "method App\\Http\\Middleware\\Maybe::handle".to_owned(),
                serde_json::json!([{
                    "kind": "every_request",
                    "middleware": "App\\Http\\Middleware\\Maybe",
                    "resolution": "by_name",
                }]),
            ),
            (
                "method App\\Http\\Middleware\\Measure::__construct".to_owned(),
                measure.clone(),
            ),
            (
                "method App\\Http\\Middleware\\Measure::handle".to_owned(),
                measure.clone(),
            ),
            (
                "method App\\Http\\Middleware\\Measure::terminate".to_owned(),
                measure,
            ),
            (
                "method App\\Http\\Middleware\\Prefixed::handle".to_owned(),
                every_request("App\\Http\\Middleware\\Prefixed"),
            ),
            (
                "method App\\Http\\Middleware\\Removed::handle".to_owned(),
                serde_json::json!([]),
            ),
            (
                "method App\\Http\\Middleware\\Trim::handle".to_owned(),
                every_request("App\\Http\\Middleware\\Trim"),
            ),
            (
                "method App\\Http\\Middleware\\WebOnly::handle".to_owned(),
                serde_json::json!([]),
            ),
        ]);
        assert_eq!(found, expected);
    }

    #[test]
    fn a_kernel_lists_the_global_middleware_when_the_application_does_not() {
        let bootstrap = "<?php\n\nreturn Illuminate\\Foundation\\Application::configure(basePath: dirname(__DIR__))->create();\n";
        let kernel = "<?php\n\nnamespace App\\Http;\n\nuse App\\Http\\Middleware\\KernelOnly;\n\nfinal class Kernel extends \\Illuminate\\Foundation\\Http\\Kernel\n{\n    protected $middleware = [KernelOnly::class];\n}\n";
        let project = project(&[
            (BOOTSTRAP, Some(bootstrap)),
            ("app/Http/Kernel.php", Some(kernel)),
        ]);
        let found = entries(
            &project,
            &[
                "app/Http/Middleware/KernelOnly.php",
                "app/Http/Middleware/Measure.php",
            ],
        );
        assert_eq!(
            found.get("method App\\Http\\Middleware\\KernelOnly::handle"),
            Some(&every_request("App\\Http\\Middleware\\KernelOnly"))
        );
        assert_eq!(
            found.get("method App\\Http\\Middleware\\Measure::handle"),
            Some(&serde_json::json!([]))
        );
    }
}
