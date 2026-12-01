#[cfg(test)]
mod registrations {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{
        Changed, FileChange, Graph, Index, Project, Request, Resolution, Revision, RouteTable,
        Routes,
    };

    const CALLS: &str = "app/Uses/Calls.php";
    const BOOT: &str = "App\\Providers\\AppServiceProvider::boot";
    const REGISTERED_KINDS: [&str; 5] = [
        "provider",
        "macro",
        "driver",
        "configured",
        "exception_handler",
    ];

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/registrations");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX
            .get_or_init(|| return Index::build(&Project::open(&root()).unwrap()).unwrap());
    }

    fn uses(targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return format!("method {target}").parse().unwrap())
                .collect(),
            within: vec![CALLS.to_owned()],
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return (
                    format!("{}:{} {}", found.path, found.line, found.target),
                    found.resolution,
                );
            })
            .collect();
    }

    fn typed(line: u32, target: &str) -> (String, Resolution) {
        return (format!("{CALLS}:{line} method {target}"), Resolution::Typed);
    }

    fn by_name(line: u32, target: &str) -> (String, Resolution) {
        return (
            format!("{CALLS}:{line} method {target}"),
            Resolution::ByName,
        );
    }

    #[test]
    fn a_call_reaches_the_macros_and_drivers_a_provider_registers() {
        assert_eq!(
            uses(&[BOOT]),
            [
                typed(19, BOOT),
                typed(20, BOOT),
                typed(28, BOOT),
                typed(31, BOOT),
                by_name(33, BOOT),
                typed(34, BOOT),
                typed(55, BOOT),
                typed(56, BOOT),
                typed(58, BOOT),
                typed(59, BOOT),
                typed(60, BOOT),
                typed(61, BOOT),
                typed(74, BOOT),
            ],
            "Str::handleize and Collection::evens run the closures boot() registers; Stringable keeps its own \
             macros and Str::lower is a real method; the backups disk uses the dropbox driver and the local disk \
             and the default disk do not; the graylog channel uses the graylog driver and the default channel \
             comes from LOG_CHANNEL, so Log::info possibly does; the api guard uses the token request guard and \
             the ldap user provider while the default web guard uses neither; the Request facade and the request \
             it resolves to share the macro and path() is a real method; a model forwards to its Eloquent builder \
             and that builder mixes in the query builder; every Carbon class shares Carbon's global macros; \
             Cache::get uses the default store, whose driver is mongo, and the file store does not"
        );
    }

    #[test]
    fn a_manager_driver_runs_when_named_or_when_it_is_the_configured_default() {
        let boot = "App\\Providers\\ReportProvider::boot";
        assert_eq!(
            uses(&[boot]),
            [typed(66, boot), typed(68, boot)],
            "driver('pdf') names it; render() is forwarded to the default driver, which getDefaultDriver() \
             reads from reports.driver; csv is another driver and getDefaultDriver() is a real method"
        );
    }

    #[test]
    fn a_mixin_method_runs_for_the_macro_it_names() {
        assert_eq!(
            uses(&[
                "App\\Support\\StrMixin::slugish",
                "App\\Support\\StrMixin::hidden"
            ]),
            [typed(21, "App\\Support\\StrMixin::slugish")],
            "Str::mixin registers every public and protected method of StrMixin as a macro of its own name"
        );
    }

    #[test]
    fn registering_a_mixin_runs_each_of_its_methods() {
        let request = Request {
            targets: vec!["method App\\Support\\StrMixin::slugish".parse().unwrap()],
            within: vec!["app/Providers/AppServiceProvider.php".to_owned()],
        };
        let found: Vec<(String, Resolution)> = index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return (format!("{}:{}", found.path, found.line), found.resolution))
            .collect();
        assert_eq!(
            found,
            [(
                "app/Providers/AppServiceProvider.php:39".to_owned(),
                Resolution::Typed
            )],
            "Macroable::mixin invokes every method of the mixin to get the closure it registers"
        );
    }

    #[test]
    fn a_configured_log_callback_runs_when_its_channel_is_created() {
        assert_eq!(
            uses(&[
                "App\\Logging\\Tapper::__invoke",
                "App\\Logging\\CreateLogger::__invoke"
            ]),
            [
                typed(32, "App\\Logging\\CreateLogger::__invoke"),
                by_name(33, "App\\Logging\\CreateLogger::__invoke"),
                by_name(33, "App\\Logging\\Tapper::__invoke"),
            ],
            "the custom channel is made by its via class and the daily channel is tapped; the default channel \
             is LOG_CHANNEL with daily as its fallback, so Log::info possibly creates either"
        );
    }

    #[test]
    fn resolving_a_deferred_service_loads_its_provider() {
        assert_eq!(
            uses(&["App\\Providers\\LazyProvider::register"]),
            [typed(40, "App\\Providers\\LazyProvider::register")],
            "LazyProvider is deferrable and provides Lazy, so resolving Lazy registers it"
        );
    }

    #[test]
    fn a_reportable_callback_runs_for_throws_of_its_exception_type() {
        assert_eq!(
            uses(&["App\\Exceptions\\Handler::register"]),
            [typed(45, "App\\Exceptions\\Handler::register")],
            "the callback takes PaymentFailed, which CardDeclined extends; QuotaExceeded is not one"
        );
    }

    #[test]
    fn a_driver_registered_on_an_untyped_receiver_is_reported() {
        let untyped: Vec<String> = index()
            .uses(&Request {
                targets: vec![format!("method {BOOT}").parse().unwrap()],
                within: vec![CALLS.to_owned()],
            })
            .untyped
            .into_iter()
            .map(|untyped| return format!("{} {}", untyped.path, untyped.error))
            .filter(|line| return line.contains("registers"))
            .collect();
        assert_eq!(
            untyped,
            [format!(
                "app/Providers/AppServiceProvider.php {BOOT} registers a driver on a receiver opcov cannot type, so the code it registers has no consumers"
            )],
            "the container's own extend() is no driver, the private manager() helper returns mixed"
        );
    }

    fn whole(path: &str) -> FileChange {
        return FileChange {
            path: path.to_owned(),
            changed: Changed::Whole,
        };
    }

    fn registered(entry: &serde_json::Value) -> bool {
        let kind = entry["kind"].as_str().unwrap();
        return REGISTERED_KINDS.contains(&kind)
            || kind == "listener"
                && entry["events"]
                    .as_array()
                    .is_some_and(|events| return !events.is_empty());
    }

    #[test]
    fn each_registration_is_an_entry_point() {
        let changed = [
            "app/Providers/AppServiceProvider.php",
            "app/Providers/LazyProvider.php",
            "app/Providers/UnlistedProvider.php",
            "app/Exceptions/Handler.php",
            "app/Support/StrMixin.php",
            "app/Logging/Tapper.php",
            "app/Listeners/WarmCaches.php",
            "app/Support/QuotaPage.php",
        ]
        .map(whole);
        let project = Project::open(&root()).unwrap();
        let routes =
            RouteTable::new(&Routes::parse(b"[]".as_slice()).unwrap(), &project, index()).unwrap();
        let revision = Revision {
            index: index(),
            changes: &changed,
        };
        let graph = serde_json::to_value(Graph::walk(revision, revision, &routes, &[], 1).unwrap())
            .unwrap();
        let entries: Vec<String> = graph["nodes"]
            .as_array()
            .unwrap()
            .iter()
            .filter_map(|node| {
                let owned: Vec<&serde_json::Value> = node["entries"]
                    .as_array()
                    .unwrap()
                    .iter()
                    .filter(|entry| return registered(entry))
                    .collect();
                return (!owned.is_empty()).then(|| {
                    return format!(
                        "{} {}",
                        node["id"].as_str().unwrap(),
                        serde_json::to_string(&owned).unwrap()
                    );
                });
            })
            .collect();
        assert_eq!(
            entries,
            [
                r#"method App\Exceptions\Handler::register [{"kind":"exception_handler","handles":"reported","exceptions":["App\\Exceptions\\PaymentFailed"]}]"#,
                r#"method App\Listeners\WarmCaches::handle [{"kind":"listener","events":["Laravel\\Octane\\Events\\WorkerStarting"]}]"#,
                r#"method App\Logging\Tapper::__invoke [{"kind":"configured","key":"logging.channels.daily.tap"}]"#,
                r#"method App\Providers\AppServiceProvider::boot [{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"boot"},{"kind":"macro","classes":["Carbon\\Traits\\Macro"],"name":"quarterName"},{"kind":"macro","classes":["Illuminate\\Database\\Eloquent\\Builder"],"name":"whereActive"},{"kind":"macro","classes":["Illuminate\\Database\\Query\\Builder"],"name":"explainPlan"},{"kind":"macro","classes":["Illuminate\\Http\\Request"],"name":"tenant"},{"kind":"macro","classes":["Illuminate\\Support\\Collection"],"name":"evens"},{"kind":"macro","classes":["Illuminate\\Support\\Str"],"name":"handleize"},{"kind":"driver","manager":"Illuminate\\Auth\\AuthManager","driver":"ldap"},{"kind":"driver","manager":"Illuminate\\Auth\\AuthManager","driver":"token"},{"kind":"driver","manager":"Illuminate\\Cache\\CacheManager","driver":"mongo"},{"kind":"driver","manager":"Illuminate\\Filesystem\\FilesystemManager","driver":"dropbox"},{"kind":"driver","manager":"Illuminate\\Log\\LogManager","driver":"graylog"}]"#,
                r#"method App\Providers\AppServiceProvider::register [{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"register"}]"#,
                r#"method App\Providers\AppServiceProvider::warm [{"kind":"provider","provider":"App\\Providers\\AppServiceProvider","phase":"boot"}]"#,
                r#"method App\Providers\LazyProvider::register [{"kind":"provider","provider":"App\\Providers\\LazyProvider","phase":"register","load":{"deferred":["App\\Services\\Lazy"]}}]"#,
                r#"method App\Support\StrMixin::slugish [{"kind":"macro","classes":["Illuminate\\Support\\Str"],"name":"slugish"}]"#,
                r#"script bootstrap/app.php [{"kind":"exception_handler","handles":"rendered","exceptions":["App\\Exceptions\\QuotaExceeded"]}]"#,
            ],
            "registered providers' register and boot run on every request, a deferred one when its service \
             resolves, a method boot() hands to booted() runs with it, and UnlistedProvider is never registered; boot's closures are macros and drivers; the \
             tap class, the Octane listener, the legacy handler's reportable callback and bootstrap/app.php's \
             render callback are entered by the framework"
        );
    }
}
