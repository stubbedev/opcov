#[cfg(test)]
mod container {
    use std::collections::BTreeMap;
    use std::path::{Path, PathBuf};

    use opcov_php::{Index, Overlaid, Project, Refresh, Request, Resolution, Unknown};

    const USES: &str = "app/Uses/Resolutions.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/container");
    }

    fn index() -> Index {
        return Index::build(&Project::open(&root()).unwrap()).unwrap();
    }

    fn uses(index: &Index, within: &str, targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return format!("method {target}").parse().unwrap())
                .collect(),
            within: vec![within.to_owned()],
        };
        return index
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

    fn typed(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Typed);
    }

    fn dispatched(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Dispatched);
    }

    fn unknown_receiver(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Unresolved(Unknown::Receiver));
    }

    #[test]
    fn a_string_key_resolves_through_every_container_entry_point() {
        let index = index();
        let run = "method App\\Services\\Reports::run";
        let expected: Vec<(String, Resolution)> = (26..=34)
            .map(|line| return typed(&format!("{USES}:{line} {run}")))
            .chain([
                unknown_receiver(&format!("{USES}:35 {run}")),
                typed(&format!("{USES}:71 {run}")),
                typed(&format!("{USES}:77 {run}")),
                typed(&format!("{USES}:78 {run}")),
            ])
            .collect();
        assert_eq!(
            uses(&index, USES, &["App\\Services\\Reports::run"]),
            expected,
            "app(), resolve(), make(), App::make(), $app[...], makeWith(), get(), an alias() key and a key bound \
             through another key's resolution type the call, an unbound key stays by name, $app->key resolves the key, \
             a closure's untyped $app is the container, and the real-time \
             facade Facades\\App\\Services\\Reports forwards to the class"
        );
    }

    #[test]
    fn a_class_abstract_narrows_to_its_concrete_only_when_bound_once_unconditionally() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                USES,
                &[
                    "App\\Services\\StripeGateway::refund",
                    "App\\Services\\PaypalGateway::refund",
                    "App\\Services\\Dhl::track",
                    "App\\Services\\Ups::track",
                    "App\\Services\\FileStore::put",
                    "App\\Services\\RedisStore::put",
                    "App\\Services\\SyncQueue::push",
                    "App\\Services\\RedisQueue::push",
                    "App\\Services\\SmtpMailer::send",
                    "App\\Services\\LogMailer::send",
                ],
            ),
            [
                typed("app/Uses/Resolutions.php:40 method App\\Services\\StripeGateway::refund"),
                dispatched("app/Uses/Resolutions.php:41 method App\\Services\\Dhl::track"),
                dispatched("app/Uses/Resolutions.php:41 method App\\Services\\Ups::track"),
                typed("app/Uses/Resolutions.php:45 method App\\Services\\FileStore::put"),
                dispatched("app/Uses/Resolutions.php:46 method App\\Services\\RedisQueue::push"),
                dispatched("app/Uses/Resolutions.php:46 method App\\Services\\SyncQueue::push"),
                typed("app/Uses/Resolutions.php:48 method App\\Services\\SmtpMailer::send"),
                typed("app/Uses/Resolutions.php:76 method App\\Services\\StripeGateway::refund"),
            ],
            "bind(), a lone #[Bind] and a closure bound by its return type narrow to the concrete, through get() too; \
             bindings in branches and an environment-specific #[Bind] keep the abstract, so its implementations are \
             only possibly reached"
        );
    }

    #[test]
    fn provider_properties_and_bootstrap_builder_arrays_bind() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                USES,
                &[
                    "App\\Services\\SystemClock::tick",
                    "App\\Services\\FrozenClock::tick",
                    "App\\Services\\CsvExporter::export",
                    "App\\Services\\JsonExporter::export",
                ],
            ),
            [
                typed("app/Uses/Resolutions.php:43 method App\\Services\\SystemClock::tick"),
                typed("app/Uses/Resolutions.php:44 method App\\Services\\CsvExporter::export"),
                typed("app/Uses/Resolutions.php:47 method App\\Services\\CsvExporter::export"),
            ],
            "$bindings, $singletons, withBindings() and withSingletons() bind like bind() and singleton()"
        );
    }

    #[test]
    fn extenders_decorate_and_framework_keys_resolve_through_their_core_aliases() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                USES,
                &[
                    "App\\Services\\CachedLedger::cachedOnly",
                    "App\\Services\\Journal::journalOnly",
                    "App\\Services\\Maybe::maybeOnly",
                    "Illuminate\\Cache\\CacheManager::store",
                    "Illuminate\\Database\\DatabaseManager::connection",
                ],
            ),
            [
                typed("app/Uses/Resolutions.php:53 method App\\Services\\CachedLedger::cachedOnly"),
                typed("app/Uses/Resolutions.php:54 method App\\Services\\Journal::journalOnly"),
                typed("app/Uses/Resolutions.php:55 method App\\Services\\Maybe::maybeOnly"),
                typed("app/Uses/Resolutions.php:61 method Illuminate\\Cache\\CacheManager::store"),
                typed(
                    "app/Uses/Resolutions.php:62 method Illuminate\\Database\\DatabaseManager::connection"
                ),
            ],
            "an extender's return replaces the service, one returning its argument keeps it, bindIf() binds a key, \
             and 'cache' and 'db' resolve to the classes Application aliases them to"
        );
    }

    #[test]
    fn a_route_model_binding_is_no_container_binding() {
        let index = index();
        assert_eq!(
            uses(&index, USES, &["App\\Services\\Post::publish"]),
            [unknown_receiver(
                "app/Uses/Resolutions.php:56 method App\\Services\\Post::publish"
            )],
            "Route::bind() is called on the router facade, not on the container"
        );
    }

    #[test]
    fn a_facade_whose_accessor_a_provider_property_binds_forwards_to_the_concrete() {
        let index = index();
        assert_eq!(
            uses(&index, USES, &["App\\Services\\BillingService::invoice"]),
            [typed(
                "app/Uses/Resolutions.php:70 method App\\Services\\BillingService::invoice"
            )],
            "the accessor 'billing' is bound by $singletons"
        );
    }

    #[test]
    fn contextual_bindings_and_attributes_type_what_a_parameter_receives() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                "app/Http",
                &[
                    "App\\Services\\S3Filesystem::upload",
                    "App\\Services\\LocalFilesystem::upload",
                    "App\\Services\\DailyReport::render",
                    "App\\Services\\WeeklyReport::render",
                    "App\\Services\\AcmeTenant::identify",
                    "App\\Services\\OtherTenant::identify",
                    "App\\Services\\FakeConnection::getDriverName",
                    "Illuminate\\Database\\Connection::getDriverName",
                ],
            ),
            [
                typed(
                    "app/Http/ArchiveController.php:15 method App\\Services\\S3Filesystem::upload"
                ),
                typed("app/Http/AudioController.php:15 method App\\Services\\S3Filesystem::upload"),
                typed("app/Http/AvatarUploader.php:9 method App\\Services\\S3Filesystem::upload"),
                dispatched(
                    "app/Http/BannerUploader.php:9 method App\\Services\\LocalFilesystem::upload"
                ),
                dispatched(
                    "app/Http/BannerUploader.php:9 method App\\Services\\S3Filesystem::upload"
                ),
                typed("app/Http/Digest.php:12 method App\\Services\\DailyReport::render"),
                typed("app/Http/Digest.php:12 method App\\Services\\WeeklyReport::render"),
                typed(
                    "app/Http/ExportController.php:15 method App\\Services\\S3Filesystem::upload"
                ),
                typed("app/Http/Gifts.php:17 method App\\Services\\S3Filesystem::upload"),
                typed(
                    "app/Http/ImportController.php:15 method App\\Services\\S3Filesystem::upload"
                ),
                typed("app/Http/PhotoController.php:15 method App\\Services\\S3Filesystem::upload"),
                typed("app/Http/ReportMailer.php:10 method App\\Services\\DailyReport::render"),
                typed("app/Http/ReportMailer.php:10 method App\\Services\\WeeklyReport::render"),
                typed(
                    "app/Http/Stats.php:16 method Illuminate\\Database\\Connection::getDriverName"
                ),
                typed("app/Http/Tenancy.php:16 method App\\Services\\AcmeTenant::identify"),
                dispatched(
                    "app/Http/VideoController.php:15 method App\\Services\\LocalFilesystem::upload"
                ),
                dispatched(
                    "app/Http/VideoController.php:15 method App\\Services\\S3Filesystem::upload"
                ),
            ],
            "when()->needs()->give(), App::when(), a builder kept in a variable, when([...]) and giveTagged() type \
             only their consumers, an inherited constructor's promoted property included, and an unbound consumer \
             possibly reaches every implementation; #[Give], #[Tag], #[DB] and an \
             application attribute type the parameter by what they resolve to"
        );
    }

    #[test]
    fn tagged_resolves_every_tagged_binding() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                USES,
                &[
                    "App\\Services\\DailyReport::render",
                    "App\\Services\\WeeklyReport::render"
                ],
            ),
            [
                typed("app/Uses/Resolutions.php:64 method App\\Services\\DailyReport::render"),
                typed("app/Uses/Resolutions.php:64 method App\\Services\\WeeklyReport::render"),
            ],
            "tagged() yields what each abstract tagged with the name resolves to"
        );
    }

    #[test]
    fn a_body_edit_in_a_class_whose_parameters_the_container_typed_refreshes_like_a_fresh_build() {
        let mut index = index();
        let edited = |path: &str| {
            let source = std::fs::read_to_string(root().join(path)).unwrap();
            let changed =
                source.replace("->upload();", "->upload();\n        $this->disk->upload();");
            let project = Project::open(&root()).unwrap().overlaid(BTreeMap::from([(
                PathBuf::from(path),
                Overlaid::Contents(changed.into_bytes()),
            )]));
            return (project, root().join(path));
        };
        let (project, path) = edited("app/Http/VideoController.php");
        assert_eq!(
            index.refresh(&project, &[path.as_path()]).unwrap(),
            Refresh::Updated(vec!["app/Http/VideoController.php".to_owned()]),
            "nothing the container decides depends on VideoController"
        );
        let (project, path) = edited("app/Http/PhotoController.php");
        assert_eq!(
            index.refresh(&project, &[path.as_path()]).unwrap(),
            Refresh::Updated(vec!["app/Http/PhotoController.php".to_owned()]),
            "the container's narrowing is derived again with the edited body"
        );
        let uploads = [
            "App\\Services\\LocalFilesystem::upload",
            "App\\Services\\S3Filesystem::upload",
        ];
        let served = uses(&index, "app/Http/PhotoController.php", &uploads);
        assert_eq!(
            served,
            uses(
                &Index::build(&project).unwrap(),
                "app/Http/PhotoController.php",
                &uploads
            ),
            "the served index answers like a fresh build"
        );
        assert!(
            served
                .iter()
                .filter(|(_, resolution)| return *resolution == Resolution::Typed)
                .count()
                == 2,
            "both uploads reach the contextually bound filesystem: {served:?}"
        );
    }

    #[test]
    fn a_facade_whose_accessor_resolves_to_alternatives_forwards_to_each() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                USES,
                &[
                    "App\\Services\\SmsNotifier::deliver",
                    "App\\Services\\MailNotifier::deliver",
                ],
            ),
            [
                typed("app/Uses/Resolutions.php:42 method App\\Services\\SmsNotifier::deliver"),
                typed("app/Uses/Resolutions.php:79 method App\\Services\\MailNotifier::deliver"),
                typed("app/Uses/Resolutions.php:79 method App\\Services\\SmsNotifier::deliver"),
            ],
            "$bindings binds Notifier to SmsNotifier, and 'notify' is bound in two branches, so its facade reaches both"
        );
    }

    #[test]
    fn closures_the_container_calls_get_their_untyped_parameters_typed() {
        let index = index();
        assert_eq!(
            uses(
                &index,
                "app/Providers",
                &[
                    "App\\Services\\Journal::journalOnly",
                    "App\\Services\\Reports::run"
                ],
            ),
            [
                typed(
                    "app/Providers/ContainerServiceProvider.php:89 method App\\Services\\Journal::journalOnly"
                ),
                typed(
                    "app/Providers/ContainerServiceProvider.php:94 method App\\Services\\Reports::run"
                ),
            ],
            "an extender's first parameter is the service it extends and a resolving callback's is the resolved object"
        );
    }
}
