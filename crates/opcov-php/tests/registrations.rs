#[cfg(test)]
mod registrations {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{
        Changed, FileChange, Graph, Index, Project, Query, Request, Resolution, Revision,
        RouteTable, Routes, Tree,
    };

    const CALLS: &str = "app/Uses/Calls.php";
    const PROVIDER: &str = "app/Providers/AppServiceProvider.php";
    const BOOT: &str = "App\\Providers\\AppServiceProvider::boot";
    const REROUTES: u32 = 95;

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

    fn lines(target: &str, from: u32) -> Vec<u32> {
        let request = Request {
            targets: vec![format!("method {target}").parse().unwrap()],
            within: vec![CALLS.to_owned()],
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .filter(|found| return found.line >= from)
            .map(|found| return found.line)
            .collect();
    }

    fn among(target: &str, wanted: &[u32]) -> Vec<u32> {
        return lines(target, 0)
            .into_iter()
            .filter(|line| return wanted.contains(line))
            .collect();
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
                typed(88, BOOT),
            ],
            "Str::handleize and Collection::evens run the closures boot() registers; Stringable keeps its own \
             macros and Str::lower is a real method; the backups disk uses the dropbox driver and the local disk \
             and the default disk do not; the graylog channel uses the graylog driver and the default channel \
             comes from LOG_CHANNEL, so Log::info possibly does; the api guard uses the token request guard and \
             the ldap user provider while the default web guard uses neither; the Request facade and the request \
             it resolves to share the macro and path() is a real method; a model forwards to its Eloquent builder \
             and that builder mixes in the query builder; every Carbon class shares Carbon's global macros; \
             Cache::get uses the default store, whose driver is mongo, and the file store does not; \
             Storage::cloud() uses filesystems.cloud, the backups disk"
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
    fn a_database_extension_is_keyed_by_connection_name_or_driver() {
        let warehouse = "App\\Providers\\WarehouseProvider::boot";
        let analytics = "App\\Providers\\AnalyticsProvider::boot";
        assert_eq!(
            uses(&[warehouse, analytics]),
            [typed(80, warehouse), typed(81, analytics)],
            "DatabaseManager::makeConnection tries the extension under the connection's name, then under its \
             driver; the default mysql connection, which DB::table uses, matches neither"
        );
    }

    #[test]
    fn a_redis_client_extension_serves_every_connection_of_the_configured_client() {
        let boot = "App\\Providers\\RedisProvider::boot";
        assert_eq!(
            uses(&[boot]),
            [by_name(84, boot)],
            "RedisManager's connector is picked by database.redis.client, which REDIS_CLIENT overrides; the \
             Redis facade's 'redis' key is bound, so it resolves to the binding and not to PHP's \\Redis class, \
             since container keys are case-sensitive"
        );
    }

    #[test]
    fn a_multiple_instance_manager_reads_its_instances_from_its_own_config() {
        let boot = "App\\Providers\\PoolProvider::boot";
        assert_eq!(
            uses(&[boot]),
            [typed(85, boot), typed(87, boot)],
            "getInstanceConfig() reads pools.instances.<name> and getDefaultInstance() pools.default; primary \
             uses the sqs driver, backup does not, and publish() is forwarded to the default instance"
        );
    }

    #[test]
    fn a_queued_job_reaches_the_connector_of_its_connection() {
        let boot = "App\\Providers\\QueueProvider::boot";
        assert_eq!(
            uses(&[boot]),
            [typed(89, boot), typed(91, boot), typed(98, boot)],
            "ShipOrder's $connection is fifo, whose driver is sqs-fifo; SendInvoice goes to the default redis \
             connection unless onConnection('fifo') reroutes it, and the same instance call on a ShipOrder \
             reroutes it too"
        );
    }

    #[test]
    fn a_class_side_on_connection_reroutes_nothing() {
        let boot = "App\\Providers\\QueueProvider::boot";
        assert_eq!(
            lines(boot, REROUTES),
            [98],
            "onConnection is Queueable's and PendingDispatch's instance method, so the class-side call on line \
             97 reroutes nothing while the instance call that names fifo does"
        );
    }

    #[test]
    fn a_manager_selector_answers_the_facade_and_the_manager_object() {
        assert_eq!(
            among(BOOT, &[28, 29]),
            [28],
            "Storage::disk('backups') is the facade's class-side selector and names the disk whose driver boot \
             registers, while the local disk's driver is no dropbox"
        );
        assert_eq!(
            among("App\\Providers\\PoolProvider::boot", &[85, 86]),
            [85],
            "$pool->instance('primary') is the manager's object-side selector and names the instance whose \
             driver boot registers, while backup's driver is sync"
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
    fn a_macro_answers_the_class_it_registers_on_from_either_side() {
        let request = Request {
            targets: vec![format!("method {BOOT}").parse().unwrap()],
            within: vec!["app/Uses/Forwards.php".to_owned()],
        };
        let found: Vec<(String, Resolution)> = index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return (format!("{}:{}", found.path, found.line), found.resolution))
            .collect();
        assert_eq!(
            found,
            [
                ("app/Uses/Forwards.php:11".to_owned(), Resolution::Typed),
                ("app/Uses/Forwards.php:12".to_owned(), Resolution::Typed),
            ],
            "Str::macro installs handleize in Str's macro table, which __callStatic serves to Str::handleize() \
             and __call serves to $str->handleize(), so one entry answers the class side and the instance side"
        );
        assert_eq!(
            among(BOOT, &[22]),
            Vec::<u32>::new(),
            "handleize is a macro of Str alone, so the Stringable instance keeps its own macros"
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
            [
                typed(40, "App\\Providers\\LazyProvider::register"),
                typed(92, "App\\Providers\\LazyProvider::register"),
            ],
            "LazyProvider is deferrable and provides Lazy, so resolving Lazy registers it, and its when() \
             lists CachesWarmed, so that event loads it too"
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

    fn changed(ranges: Vec<(u32, u32)>) -> Tree {
        return index()
            .answer(&Query {
                changes: vec![FileChange {
                    path: PROVIDER.to_owned(),
                    changed: Changed::Parts {
                        ranges,
                        deletions: Vec::new(),
                    },
                }],
                request: Request {
                    targets: Vec::new(),
                    within: vec![CALLS.to_owned()],
                },
                depth: 2,
            })
            .tree;
    }

    fn consumers(tree: &Tree) -> Vec<String> {
        return tree
            .consumers
            .iter()
            .map(|consumer| {
                let uses: Vec<&str> = consumer.uses.iter().map(String::as_str).collect();
                return format!(
                    "{} {}:{}-{} {} uses {}",
                    consumer.depth,
                    consumer.path,
                    consumer.first,
                    consumer.last,
                    consumer.member.as_deref().unwrap_or("-"),
                    uses.join(", ")
                );
            })
            .collect();
    }

    #[test]
    fn a_change_outside_boot_s_closures_has_no_consumers() {
        let tree = changed(vec![(39, 39)]);
        let named: Vec<String> = tree
            .changed
            .iter()
            .map(|member| return member.target.to_string())
            .collect();
        assert_eq!(named, [format!("method {BOOT}")]);
        assert_eq!(
            consumers(&tree),
            Vec::<String>::new(),
            "Str::mixin(new StrMixin()) is a plain statement in boot(), outside every registered closure"
        );
    }

    #[test]
    fn a_change_inside_a_registered_closure_consumes_that_macro_only() {
        let tree = changed(vec![(32, 32)]);
        assert_eq!(
            consumers(&tree),
            [format!(
                "1 {CALLS}:17-24 method App\\Uses\\Calls::macros uses method {BOOT}"
            )],
            "the changed line is inside the closure Str::macro('handleize', ...) registers, so only its use runs"
        );
    }

    fn whole(path: &str) -> FileChange {
        return FileChange {
            path: path.to_owned(),
            changed: Changed::Whole,
        };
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
            .filter(|node| return !node["entries"].as_array().unwrap().is_empty())
            .map(|node| return format!("{} {}", node["id"].as_str().unwrap(), node["entries"]))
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
                r#"method App\Providers\LazyProvider::register [{"kind":"provider","provider":"App\\Providers\\LazyProvider","phase":"register","load":{"deferred":{"services":["App\\Services\\Lazy"],"events":["App\\Events\\CachesWarmed"]}}}]"#,
                r#"method App\Support\StrMixin::slugish [{"kind":"macro","classes":["Illuminate\\Support\\Str"],"name":"slugish"}]"#,
                r#"script bootstrap/app.php [{"kind":"exception_handler","handles":"rendered","exceptions":["App\\Exceptions\\QuotaExceeded"]}]"#,
            ],
            "registered providers' register and boot run on every request, a deferred one when its service \
             resolves, a method boot() hands to booted() runs with it, and UnlistedProvider is never registered; boot's closures are macros and drivers; the \
             tap class, the Octane listener, the legacy handler's reportable callback and bootstrap/app.php's \
             render callback are entered by the framework; \
             none of them is a listener of any event or a model hook, because the framework's \
             EventServiceProvider::listens() returns its empty $listen"
        );
    }
}
