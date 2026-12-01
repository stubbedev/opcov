#[cfg(test)]
mod testing_edges {
    use std::fs;
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request, Search};

    const ORDERS: &str = "tests/Feature/OrderTest.php";
    const REPORTS: &str = "tests/Feature/ReportTest.php";
    const MOCKS: &str = "tests/Feature/MockTest.php";
    const FAKES: &str = "tests/Feature/FakeTest.php";
    const REGISTRATIONS: &str = "tests/Feature/RegistrationTest.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/testing_edges");
    }

    fn project() -> &'static Project {
        static PROJECT: OnceLock<Project> = OnceLock::new();
        return PROJECT.get_or_init(|| return Project::open(&root()).unwrap().with_development());
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| return Index::build(project()).unwrap());
    }

    fn request(targets: &[&str], within: &str) -> Request {
        return Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec![within.to_owned()],
        };
    }

    fn rendered(search: Search) -> Vec<String> {
        return search
            .uses
            .into_iter()
            .map(|found| {
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
    }

    fn uses(targets: &[&str], within: &str) -> Vec<String> {
        return rendered(index().uses(&request(targets, within)));
    }

    fn expected(path: &str, lines: &[(u32, &str, &str)]) -> Vec<String> {
        return lines
            .iter()
            .map(|(line, target, resolution)| return format!("{path}:{line} {target} {resolution}"))
            .collect();
    }

    const INDEX_ACTION: &str = "method App\\Http\\Controllers\\OrderController::index";
    const CREATE: &str = "method App\\Http\\Controllers\\OrderController::create";
    const STORE: &str = "method App\\Http\\Controllers\\OrderController::store";
    const SHOW: &str = "method App\\Http\\Controllers\\OrderController::show";
    const UPDATE: &str = "method App\\Http\\Controllers\\OrderController::update";
    const DESTROY: &str = "method App\\Http\\Controllers\\OrderController::destroy";
    const CONSTRUCT: &str = "method App\\Http\\Controllers\\OrderController::__construct";
    const AUDIT: &str = "method App\\Http\\Middleware\\Audit::handle";
    const DASHBOARD: &str = "method App\\Http\\Controllers\\AdminController::dashboard";
    const SETTINGS: &str = "method App\\Http\\Controllers\\AdminController::settings";
    const API_INDEX: &str = "method App\\Http\\Controllers\\Api\\OrderController::index";
    const PROFILE: &str = "method App\\Http\\Controllers\\ProfileController::show";
    const REPORT: &str = "method App\\Http\\Controllers\\ReportController::__invoke";

    #[test]
    fn an_http_call_reaches_the_resource_action_its_controller_and_its_middleware() {
        let found = uses(
            &[
                INDEX_ACTION,
                CREATE,
                STORE,
                SHOW,
                UPDATE,
                DESTROY,
                CONSTRUCT,
                AUDIT,
            ],
            ORDERS,
        );
        let mut wanted = Vec::new();
        for (line, action) in [
            (21, INDEX_ACTION),
            (26, SHOW),
            (31, STORE),
            (37, UPDATE),
            (42, DESTROY),
            (47, CREATE),
        ] {
            wanted.extend(expected(
                ORDERS,
                &[
                    (line, CONSTRUCT, "Typed"),
                    (line, action, "Typed"),
                    (line, AUDIT, "Typed"),
                ],
            ));
        }
        wanted.extend(expected(
            ORDERS,
            &[
                (52, AUDIT, "Typed"),
                (74, CONSTRUCT, "ByName"),
                (74, CREATE, "ByName"),
                (74, INDEX_ACTION, "ByName"),
                (74, SHOW, "ByName"),
                (74, AUDIT, "ByName"),
            ],
        ));
        wanted.sort();
        assert_eq!(found, wanted);
    }

    #[test]
    fn route_names_and_uris_carry_the_group_prefixes_of_every_file_that_loads_them() {
        let found = uses(&[DASHBOARD, SETTINGS, API_INDEX, PROFILE], ORDERS);
        let mut wanted = expected(
            ORDERS,
            &[
                (58, PROFILE, "Typed"),
                (63, DASHBOARD, "Typed"),
                (64, SETTINGS, "Typed"),
                (69, API_INDEX, "Typed"),
                (74, DASHBOARD, "ByName"),
                (74, SETTINGS, "ByName"),
                (74, API_INDEX, "ByName"),
                (74, PROFILE, "ByName"),
            ],
        );
        wanted.sort();
        assert_eq!(found, wanted);
    }

    #[test]
    fn an_action_url_reaches_the_controller_it_names_and_an_unknown_name_reaches_nothing() {
        let found = uses(&[REPORT, DASHBOARD, INDEX_ACTION], REPORTS);
        assert_eq!(
            found,
            expected(REPORTS, &[(13, REPORT, "Typed"), (18, DASHBOARD, "Typed")])
        );
    }

    #[test]
    fn a_listed_route_table_replaces_the_routes_read_from_the_scripts() {
        let project = Project::open(&root())
            .unwrap()
            .with_development()
            .with_routes(Some(root().join("routes.json")));
        let index = Index::build(&project).unwrap();
        let found = rendered(index.uses(&request(&[INDEX_ACTION, REPORT, DASHBOARD], REPORTS)));
        assert_eq!(found, expected(REPORTS, &[(13, REPORT, "Typed")]));
    }

    #[test]
    fn a_mock_expectation_uses_the_member_of_the_mocked_class_or_the_facade_root() {
        let found = uses(
            &[
                "method App\\Services\\Ledger::record",
                "method App\\Services\\Ledger::total",
                "method App\\Services\\Ledger::close",
                "method App\\Services\\Mailer::send",
                "method App\\Services\\Mailer::queue",
                "method App\\Services\\Mailer::forget",
                "method App\\Services\\Gateway::charge",
                "method App\\Services\\Gateway::refund",
                "method App\\Services\\Gateway::settle",
                "method App\\Services\\Gateway::void",
            ],
            MOCKS,
        );
        assert_eq!(
            found,
            expected(
                MOCKS,
                &[
                    (16, "method App\\Services\\Ledger::record", "Typed"),
                    (17, "method App\\Services\\Ledger::total", "Typed"),
                    (18, "method App\\Services\\Ledger::close", "Typed"),
                    (24, "method App\\Services\\Mailer::send", "Typed"),
                    (25, "method App\\Services\\Mailer::queue", "Typed"),
                    (26, "method App\\Services\\Gateway::settle", "Typed"),
                    (32, "method App\\Services\\Gateway::charge", "Typed"),
                    (34, "method App\\Services\\Gateway::refund", "Typed"),
                    (35, "method App\\Services\\Mailer::forget", "Typed"),
                    (36, "method App\\Services\\Gateway::void", "Typed"),
                ]
            )
        );
    }

    #[test]
    fn a_call_on_a_class_that_neither_sends_requests_nor_mocks_reaches_nothing() {
        let found = uses(
            &[INDEX_ACTION, "method App\\Services\\Ledger::record"],
            "app",
        );
        assert_eq!(found, Vec::<String>::new());
    }

    #[test]
    fn routes_registered_in_routing_closures_and_providers_are_in_the_table() {
        let check = "method App\\Http\\Controllers\\ProfileController::check";
        let users = "method App\\Http\\Controllers\\Back\\UserController::index";
        let user = "method App\\Http\\Controllers\\Back\\UserController::show";
        let booted = "method App\\Http\\Controllers\\ProfileController::booted";
        let provided = "method App\\Http\\Controllers\\ProfileController::provided";
        let found = uses(&[check, users, user, booted, provided], REGISTRATIONS);
        assert_eq!(
            found,
            expected(
                REGISTRATIONS,
                &[
                    (11, check, "Typed"),
                    (12, user, "Typed"),
                    (13, users, "Typed"),
                    (14, booted, "Typed"),
                    (15, provided, "Typed"),
                ]
            )
        );
    }

    #[test]
    fn middleware_aliases_and_groups_resolve_as_laravel_resolves_them() {
        let audit = AUDIT;
        let tracked = "method App\\Http\\Middleware\\Tracked::handle";
        let authenticate = "method Illuminate\\Auth\\Middleware\\Authenticate::handle";
        let found = uses(&[audit, tracked, authenticate], REPORTS);
        let mut wanted = expected(
            REPORTS,
            &[
                (13, audit, "Typed"),
                (13, authenticate, "Typed"),
                (13, tracked, "Typed"),
                (18, tracked, "Typed"),
            ],
        );
        wanted.sort();
        assert_eq!(found, wanted);
    }

    fn copied(name: &str) -> PathBuf {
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
        let copy_root =
            Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("{name}-{}", std::process::id()));
        if copy_root.exists() {
            fs::remove_dir_all(&copy_root).unwrap();
        }
        copy(&root(), &copy_root);
        return copy_root;
    }

    #[test]
    fn a_legacy_kernel_names_the_middleware_aliases_and_groups() {
        let copy = copied("testing-edges-kernel");
        let bootstrap = fs::read_to_string(copy.join("bootstrap/app.php")).unwrap();
        let (before, rest) = bootstrap.split_once("    ->withMiddleware(").unwrap();
        let (_, after) = rest.split_once("    ->create();").unwrap();
        fs::write(
            copy.join("bootstrap/app.php"),
            format!("{before}    ->create();{after}"),
        )
        .unwrap();
        let foundation = copy.join("vendor/laravel/framework/src/Illuminate/Foundation/Http");
        fs::create_dir_all(&foundation).unwrap();
        fs::write(
            foundation.join("Kernel.php"),
            "<?php\n\nnamespace Illuminate\\Foundation\\Http;\n\nclass Kernel\n{\n    protected $middlewareGroups = [];\n\n    protected $middlewareAliases = [];\n}\n",
        )
        .unwrap();
        fs::write(
            copy.join("app/Http/Kernel.php"),
            "<?php\n\nnamespace App\\Http;\n\nuse App\\Http\\Middleware\\Audit;\nuse App\\Http\\Middleware\\Tracked;\nuse Illuminate\\Foundation\\Http\\Kernel as HttpKernel;\n\nclass Kernel extends HttpKernel\n{\n    protected $middlewareGroups = [\n        'web' => [Tracked::class],\n        'reporting' => ['audited'],\n    ];\n\n    protected $middlewareAliases = [\n        'audited' => Audit::class,\n    ];\n}\n",
        )
        .unwrap();
        let project = Project::open(&copy).unwrap().with_development();
        let index = Index::build(&project).unwrap();
        let tracked = "method App\\Http\\Middleware\\Tracked::handle";
        let found = rendered(index.uses(&request(&[AUDIT, tracked], REPORTS)));
        let mut wanted = expected(
            REPORTS,
            &[
                (13, AUDIT, "Typed"),
                (13, tracked, "Typed"),
                (18, tracked, "Typed"),
            ],
        );
        wanted.sort();
        assert_eq!(found, wanted);
    }

    #[test]
    fn a_pest_closure_sends_requests_as_the_test_case_it_is_bound_to() {
        let pest = "tests/Feature/PestOrderTest.php";
        let found = uses(&[INDEX_ACTION, STORE, SHOW, CREATE], pest);
        assert_eq!(
            found,
            expected(
                pest,
                &[
                    (7, INDEX_ACTION, "Typed"),
                    (11, STORE, "Typed"),
                    (16, SHOW, "Typed"),
                    (17, CREATE, "Typed"),
                ]
            )
        );
        assert_eq!(uses(&[INDEX_ACTION], "tests/Unit"), Vec::<String>::new());
    }

    #[test]
    fn a_phpunit_mock_uses_the_methods_it_configures() {
        let phpunit = "tests/Feature/PhpunitMockTest.php";
        let found = uses(
            &[
                "method App\\Services\\Mailer::send",
                "method App\\Services\\Mailer::queue",
                "method App\\Services\\Gateway::charge",
                "method App\\Services\\Gateway::refund",
            ],
            phpunit,
        );
        assert_eq!(
            found,
            expected(
                phpunit,
                &[
                    (14, "method App\\Services\\Mailer::send", "Typed"),
                    (15, "method App\\Services\\Gateway::charge", "Typed"),
                    (16, "method App\\Services\\Gateway::refund", "Typed"),
                    (17, "method App\\Services\\Mailer::queue", "Typed"),
                ]
            )
        );
    }

    #[test]
    fn a_fake_assertion_names_a_class_without_running_it() {
        let found = uses(
            &[
                "method App\\Listeners\\SendShipmentNotice::handle",
                "method App\\Jobs\\ShipOrder::handle",
                "method App\\Mail\\ShipmentMail::content",
                "method App\\Notifications\\Shipped::toMail",
                "method App\\Notifications\\Shipped::via",
            ],
            FAKES,
        );
        assert_eq!(found, Vec::<String>::new());
    }
}
