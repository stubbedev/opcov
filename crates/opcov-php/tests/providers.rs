#[cfg(test)]
mod providers {
    use std::collections::BTreeMap;
    use std::path::{Path, PathBuf};

    use opcov_php::{Index, Overlaid, Project, Request, Resolution, Unknown, Untyped};

    const USES: &str = "app/Uses/Resolutions.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/providers");
    }

    fn index_of(overlay: &[(&str, Overlaid)]) -> Index {
        let overlay: BTreeMap<PathBuf, Overlaid> = overlay
            .iter()
            .map(|(path, overlaid)| return (PathBuf::from(path), overlaid.clone()))
            .collect();
        return Index::build(&Project::open(&root()).unwrap().overlaid(overlay)).unwrap();
    }

    fn uses(index: &Index, targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return format!("method {target}").parse().unwrap())
                .collect(),
            within: vec![USES.to_owned()],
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

    fn typed(line: u32, target: &str) -> (String, Resolution) {
        return (format!("{USES}:{line} method {target}"), Resolution::Typed);
    }

    fn dispatched(line: u32, target: &str) -> (String, Resolution) {
        return (
            format!("{USES}:{line} method {target}"),
            Resolution::Dispatched,
        );
    }

    fn unknown_receiver(line: u32, target: &str) -> (String, Resolution) {
        return (
            format!("{USES}:{line} method {target}"),
            Resolution::Unresolved(Unknown::Receiver),
        );
    }

    const REGISTERED: [&str; 8] = [
        "App\\Services\\ListedService::listed",
        "App\\Services\\BuiltService::built",
        "App\\Services\\ConfiguredService::configured",
        "App\\Services\\ReplacementService::replacement",
        "App\\Services\\ChildService::child",
        "App\\Services\\BootedService::booted",
        "App\\Services\\BundledService::bundled",
        "App\\Services\\LazyService::deferred",
    ];

    #[test]
    fn every_way_laravel_registers_a_provider_applies_its_bindings() {
        assert_eq!(
            uses(&index_of(&[]), &REGISTERED),
            [
                typed(12, REGISTERED[0]),
                typed(13, REGISTERED[1]),
                typed(14, REGISTERED[2]),
                typed(16, REGISTERED[3]),
                typed(19, REGISTERED[4]),
                typed(20, REGISTERED[5]),
                typed(21, REGISTERED[6]),
                typed(22, REGISTERED[7]),
                typed(25, REGISTERED[0]),
            ],
            "bootstrap/providers.php, withProviders(), config/app.php's defaultProviders()->merge()->replace(), \
             register() from a provider's helper method and from boot(), an AggregateServiceProvider's $providers \
             and a deferred provider all register, and the facade over a bound key forwards to its binding"
        );
    }

    #[test]
    fn a_provider_laravel_does_not_register_binds_nothing() {
        let targets = [
            "App\\Services\\ReplacedService::replaced",
            "App\\Services\\ExceptedService::excepted",
            "App\\Services\\UnlistedService::unlisted",
        ];
        assert_eq!(
            uses(&index_of(&[]), &targets),
            [
                unknown_receiver(15, targets[0]),
                unknown_receiver(17, targets[1]),
                unknown_receiver(18, targets[2]),
            ],
            "a provider replace() swapped out, one except() removed and one nothing lists stay unregistered"
        );
    }

    #[test]
    fn a_provider_registered_in_a_branch_binds_conditionally() {
        let targets = [
            "App\\Services\\LocalMailer::send",
            "App\\Services\\SmtpMailer::send",
        ];
        assert_eq!(
            uses(&index_of(&[]), &targets),
            [
                typed(23, targets[0]),
                dispatched(24, targets[0]),
                dispatched(24, targets[1]),
            ],
            "a key the conditionally registered provider binds resolves, while the interface it binds keeps \
             its abstract because the binding may not exist, so either implementation is only possibly reached"
        );
        let unconditional = "<?php\n\nnamespace App\\Providers;\n\nuse Illuminate\\Support\\ServiceProvider;\n\n\
            class GateProvider extends ServiceProvider\n{\n    public function register(): void\n    {\n        \
            $this->app->register(LocalMailProvider::class);\n    }\n}\n";
        assert_eq!(
            uses(
                &index_of(&[(
                    "app/Providers/GateProvider.php",
                    Overlaid::Contents(unconditional.as_bytes().to_vec()),
                )]),
                &targets,
            ),
            [typed(23, targets[0]), typed(24, targets[0])],
            "registered unconditionally, the interface narrows to the one concrete the provider binds"
        );
    }

    #[test]
    fn a_registration_opcov_cannot_evaluate_is_reported() {
        let index = index_of(&[]);
        let request = Request {
            targets: vec![
                "method App\\Services\\ListedService::listed"
                    .parse()
                    .unwrap(),
            ],
            within: vec![USES.to_owned()],
        };
        assert!(
            index.uses(&request).untyped.contains(&Untyped {
                path: String::from("app/Providers/DynamicProvider.php"),
                error: String::from(
                    "line 11 registers a service provider opcov cannot evaluate, so the bindings it makes are not read"
                ),
            }),
            "register() with a provider read from configuration is reported"
        );
    }

    #[test]
    fn an_application_built_without_the_builder_skips_bootstrap_providers() {
        let legacy = "<?php\n\n$app = new Illuminate\\Foundation\\Application(dirname(__DIR__));\n\nreturn $app;\n";
        let index = index_of(&[(
            "bootstrap/app.php",
            Overlaid::Contents(legacy.as_bytes().to_vec()),
        )]);
        assert_eq!(
            uses(&index, &[REGISTERED[0], REGISTERED[2]]),
            [
                unknown_receiver(12, REGISTERED[0]),
                typed(14, REGISTERED[2])
            ],
            "without Application::configure() Laravel never merges bootstrap/providers.php, while config/app.php \
             still lists its providers"
        );
    }

    #[test]
    fn a_static_property_only_its_default_ever_sets_names_its_container_key() {
        let target = "App\\Services\\AliasedService::aliased";
        assert_eq!(
            uses(&index_of(&[]), &[target]),
            [
                typed(32, target),
                unknown_receiver(33, target),
                typed(34, target)
            ],
            "a public static property nothing assigns and a private one keep their default as the alias, \
             while one assigned elsewhere could hold anything"
        );
    }

    const VENDORED: [&str; 6] = [
        "Acme\\Toolkit\\Client::deliver",
        "Shelved\\Kit\\Shelf::put",
        "Illuminate\\Cache\\CacheManager::store",
        "Illuminate\\Filesystem\\Filesystem::exists",
        "Illuminate\\Events\\Dispatcher::dispatch",
        "Illuminate\\Foundation\\Events\\DiscoverEvents::within",
    ];

    #[test]
    fn vendor_providers_laravel_registers_apply_their_bindings() {
        assert_eq!(
            uses(&index_of(&[]), &VENDORED),
            [
                typed(26, VENDORED[0]),
                unknown_receiver(27, VENDORED[1]),
                typed(28, VENDORED[2]),
                unknown_receiver(29, VENDORED[3]),
                typed(30, VENDORED[4]),
                typed(31, VENDORED[5]),
                typed(35, VENDORED[0]),
                typed(36, VENDORED[0]),
            ],
            "a discovered package provider, a framework default, the base event provider and the builder's \
             event provider bind, an alias named by a vendor static property and a package's facade alias resolve, while a package \
             composer.json ignores and a default except() removes do not"
        );
    }

    #[test]
    fn the_framework_configuration_and_ignoring_every_package_change_the_vendor_providers() {
        let manifest = "{\"autoload\": {\"psr-4\": {\"App\\\\\": \"app/\"}}, \"extra\": {\"laravel\": {\"dont-discover\": [\"*\"]}}}";
        let index = index_of(&[
            ("config/app.php", Overlaid::Absent),
            (
                "composer.json",
                Overlaid::Contents(manifest.as_bytes().to_vec()),
            ),
        ]);
        assert_eq!(
            uses(&index, &VENDORED[..4]),
            [
                unknown_receiver(26, VENDORED[0]),
                unknown_receiver(27, VENDORED[1]),
                typed(28, VENDORED[2]),
                typed(29, VENDORED[3]),
                unknown_receiver(35, VENDORED[0]),
            ],
            "without config/app.php the framework's own configuration registers every default provider, and \
             dont-discover * discovers no package"
        );
    }

    #[test]
    fn a_cached_package_manifest_replaces_discovery() {
        let cached = "<?php return array (\n  'shelved/kit' => \n  array (\n    'providers' => \n    array (\n      0 => 'Shelved\\\\Kit\\\\KitServiceProvider',\n    ),\n  ),\n);\n";
        let index = index_of(&[(
            "bootstrap/cache/packages.php",
            Overlaid::Contents(cached.as_bytes().to_vec()),
        )]);
        assert_eq!(
            uses(&index, &VENDORED[..2]),
            [
                unknown_receiver(26, VENDORED[0]),
                typed(27, VENDORED[1]),
                unknown_receiver(35, VENDORED[0])
            ],
            "Laravel reads bootstrap/cache/packages.php instead of discovering packages, stale or not"
        );
    }

    #[test]
    fn a_cached_configuration_lists_the_providers_without_merging_bootstrap_providers() {
        let cached = "<?php return array (\n  'app' => \n  array (\n    'providers' => \n    array (\n      0 => 'App\\\\Providers\\\\ConfiguredProvider',\n    ),\n  ),\n);\n";
        let index = index_of(&[(
            "bootstrap/cache/config.php",
            Overlaid::Contents(cached.as_bytes().to_vec()),
        )]);
        assert_eq!(
            uses(&index, &[REGISTERED[0], REGISTERED[2], VENDORED[0]]),
            [
                unknown_receiver(12, REGISTERED[0]),
                typed(14, REGISTERED[2]),
                typed(26, VENDORED[0]),
                typed(35, VENDORED[0]),
                typed(36, VENDORED[0]),
            ],
            "with a cached configuration Laravel registers its app.providers and the discovered packages, \
             and merges neither bootstrap/providers.php nor withProviders()"
        );
    }
}
