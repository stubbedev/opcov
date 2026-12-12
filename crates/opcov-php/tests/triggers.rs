#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod triggers {
    use std::collections::BTreeMap;
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Overlaid, Project, Request, Resolution, Search};

    use crate::fixture::fixture_copy;

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/triggers");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap()).unwrap();
        });
    }

    fn request(within: &str, targets: &[&str]) -> Request {
        return Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec![within.to_owned()],
        };
    }

    fn search(targets: &[&str]) -> Search {
        return index().uses(&request("app/Uses", targets));
    }

    fn in_file_uses(path: &str, targets: &[&str]) -> Vec<String> {
        return listed(index().uses(&request(path, targets)));
    }

    fn listed(search: Search) -> Vec<String> {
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

    fn uses(targets: &[&str]) -> Vec<String> {
        return listed(search(targets));
    }

    fn in_file(found: &[String], path: &str) -> Vec<String> {
        return found
            .iter()
            .filter(|found| return found.starts_with(path))
            .cloned()
            .collect();
    }

    #[test]
    fn a_call_to_a_scopes_name_uses_the_scope_method() {
        let found = uses(&[
            "method App\\Models\\Post::scopePublished",
            "method App\\Models\\Post::popular",
            "method App\\Models\\Post::scopeHidden",
            "method App\\Models\\Publishable::scopeLive",
            "method App\\Models\\Comment::scopeVisible",
            "method App\\Services\\Report::scopeMonthly",
        ]);
        assert_eq!(
            found,
            [
                "app/Uses/Scopes.php:13 method App\\Models\\Post::scopePublished Typed",
                "app/Uses/Scopes.php:14 method App\\Models\\Post::scopePublished Typed",
                "app/Uses/Scopes.php:15 method App\\Models\\Post::scopePublished Typed",
                "app/Uses/Scopes.php:16 method App\\Models\\Post::scopePublished Typed",
                "app/Uses/Scopes.php:17 method App\\Models\\Comment::scopeVisible Typed",
                "app/Uses/Scopes.php:18 method App\\Models\\Comment::scopeVisible Typed",
                "app/Uses/Scopes.php:20 method App\\Models\\Publishable::scopeLive Typed",
                "app/Uses/Scopes.php:21 method App\\Models\\Post::popular Typed",
                "app/Uses/Scopes.php:25 method App\\Models\\Post::scopePublished Unresolved(Receiver)",
                "app/Uses/Scopes.php:26 method App\\Models\\Post::scopePublished Typed",
            ],
            "static, query, builder, instance and relation calls reach a scope, in a trait or marked #[Scope]; another model, a private scope and a class that is not a model do not, and an unknown receiver reaches it by name"
        );
    }

    #[test]
    fn a_real_method_with_the_scopes_name_takes_the_call_where_laravel_finds_it_first() {
        let found = uses(&[
            "method App\\Models\\Post::scopeWhere",
            "method App\\Models\\Post::scopeFeatured",
            "method App\\Models\\Post::scopeArchived",
            "method App\\Models\\Post::scopeTrending",
            "method App\\Models\\Post::scopeThroughComments",
            "method App\\Models\\Post::scopeIncrement",
            "method App\\Models\\Comment::scopeGet",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Shadowed.php:"),
            [
                "app/Uses/Shadowed.php:16 method App\\Models\\Post::scopeFeatured Typed",
                "app/Uses/Shadowed.php:17 method App\\Models\\Post::scopeArchived Typed",
                "app/Uses/Shadowed.php:23 method App\\Models\\Post::scopeThroughComments Typed",
            ],
            "builder, relation and model methods, a protected model method a static call reaches, a through call and increment take the call; a builder without the method, a protected method called from outside and a through call on the builder reach the scope"
        );
    }

    #[test]
    fn macros_mixins_and_relation_resolvers_registered_with_the_scopes_name_take_the_call() {
        let found = uses(&[
            "method App\\Models\\Post::scopeRecent",
            "method App\\Models\\Comment::scopePinned",
            "method App\\Models\\Post::scopeAuthor",
            "method App\\Models\\Post::scopeMixed",
            "method App\\Models\\Post::scopeDrafted",
            "method App\\Models\\Tag::scopeRanked",
            "method App\\Models\\Post::scopeIncrementEach",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Registered.php:"),
            [
                "app/Uses/Registered.php:16 method App\\Models\\Comment::scopePinned Typed",
                "app/Uses/Registered.php:17 method App\\Models\\Comment::scopePinned Typed",
                "app/Uses/Registered.php:20 method App\\Models\\Post::scopeAuthor Typed",
                "app/Uses/Registered.php:22 method App\\Models\\Post::scopeDrafted ByName",
                "app/Uses/Registered.php:23 method App\\Models\\Tag::scopeRanked ByName",
                "app/Uses/Registered.php:24 method App\\Models\\Tag::scopeRanked Typed",
            ],
            "Builder::macro and Builder::mixin take every builder call, Relation::macro takes relation calls, Model::__call passes incrementEach on and runs a relation resolved under the name before forwarding to the builder; a macro on an instance opcov cannot name and a resolver whose name it cannot read leave the scope reached by name"
        );
    }

    #[test]
    fn a_builder_macro_whose_name_opcov_cannot_read_leaves_every_scope_reached_by_name() {
        let project = Project::open(&root())
            .unwrap()
            .overlaid(BTreeMap::from([(
                PathBuf::from("app/Providers/Dynamic.php"),
                Overlaid::Contents(
                    b"<?php\n\nnamespace App\\Providers;\n\nuse Illuminate\\Database\\Eloquent\\Builder;\n\nfinal class Dynamic\n{\n    public function boot(string $name): void\n    {\n        Builder::macro($name, fn () => null);\n    }\n}\n"
                        .to_vec(),
                ),
            )]));
        let index = Index::build(&project).unwrap();
        let found = listed(index.uses(&request(
            "app/Uses",
            &["method App\\Models\\Post::scopePublished"],
        )));
        assert_eq!(
            in_file(&found, "app/Uses/Scopes.php:"),
            [
                "app/Uses/Scopes.php:13 method App\\Models\\Post::scopePublished ByName",
                "app/Uses/Scopes.php:14 method App\\Models\\Post::scopePublished ByName",
                "app/Uses/Scopes.php:15 method App\\Models\\Post::scopePublished ByName",
                "app/Uses/Scopes.php:16 method App\\Models\\Post::scopePublished ByName",
                "app/Uses/Scopes.php:25 method App\\Models\\Post::scopePublished Unresolved(Receiver)",
                "app/Uses/Scopes.php:26 method App\\Models\\Post::scopePublished Typed",
            ],
            "Builder::__call runs macros before named scopes, so a macro of any name may take each call that reaches the builder; the direct call does not reach it"
        );
    }

    #[test]
    fn a_private_scope_has_no_consumer_because_the_model_cannot_call_it() {
        let found = uses(&[
            "method App\\Models\\Post::scopeHidden",
            "method App\\Models\\Post::secret",
        ]);
        assert_eq!(
            found,
            Vec::<String>::new(),
            "hasNamedScope finds a private scopeHidden through method_exists, but callNamedScope calls it from Model, where a private method of Post cannot be called; isScopeMethodWithAttribute rejects a private #[Scope] method outright"
        );
    }

    #[test]
    fn a_file_naming_only_the_scope_is_analysed_for_it() {
        let found = search(&["method App\\Models\\Comment::scopeVisible"]);
        assert_eq!(
            (found.analysed, found.uses.len()),
            (1, 2),
            "app/Uses/Scopes.php calls visible() and never names scopeVisible"
        );
    }

    const SHOP: [(&str, &str); 4] = [
        (
            "bootstrap/providers.php",
            "<?php

return [
    App\\Providers\\AppServiceProvider::class,
    App\\Providers\\EventServiceProvider::class,
    App\\Shop\\ShopEvents::class,
];
",
        ),
        (
            "app/Shop/ShopEvents.php",
            "<?php

namespace App\\Shop;

use Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider;

final class ShopEvents extends EventServiceProvider
{
    protected $subscribe = [OpaqueSubscriber::class];
}
",
        ),
        (
            "app/Shop/OpaqueSubscriber.php",
            "<?php

namespace App\\Shop;

final class OpaqueSubscriber
{
    public function subscribe($events): void
    {
        $events->listen($this->configured(), [self::class, 'configured']);
    }

    public function configured(): mixed
    {
        return getenv('ORDER_EVENTS');
    }
}
",
        ),
        (
            "app/Shop/Fires.php",
            "<?php

namespace App\\Shop;

final class Fires
{
    public function run(): void
    {
        event('order.placed');
        \\App\\Jobs\\SendDigest::dispatch();
    }
}
",
        ),
    ];

    #[test]
    fn dispatching_a_job_fires_no_event() {
        let root = fixture_copy("project", "triggers-job-dispatch");
        for (path, source) in SHOP {
            let path = root.join(path);
            std::fs::create_dir_all(path.parent().unwrap()).unwrap();
            std::fs::write(path, source).unwrap();
        }
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request = Request {
            targets: vec![
                "method App\\Shop\\OpaqueSubscriber::configured"
                    .parse()
                    .unwrap(),
            ],
            within: vec!["app/Shop/Fires.php".to_owned()],
        };
        let found: Vec<(u32, Resolution)> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return (found.line, found.resolution))
            .collect();
        assert_eq!(
            found,
            [(9, Resolution::ByName)],
            "a listener of events opcov cannot read hears the event() call but not the job's Bus dispatch"
        );
    }

    #[test]
    fn an_instance_call_on_the_gate_facade_is_no_gate_check() {
        assert_eq!(
            in_file(
                &uses(&["method App\\Policies\\LedgerPolicy::update"]),
                "app/Uses/Abilities.php:",
            ),
            [
                "app/Uses/Abilities.php:13 method App\\Policies\\LedgerPolicy::update Typed",
                "app/Uses/Abilities.php:14 method App\\Policies\\LedgerPolicy::update Typed",
                "app/Uses/Abilities.php:15 method App\\Policies\\LedgerPolicy::update Unresolved(Receiver)",
                "app/Uses/Abilities.php:17 method App\\Policies\\LedgerPolicy::update Unresolved(Receiver)",
            ],
            "Gate::allows is the facade's class-side entry, so an instance call on a Gate facade is no check; the contract and an unknown receiver still are, on either side"
        );
    }

    #[test]
    fn a_middleware_built_in_a_controller_authorizes_the_action_its_bound_model_names() {
        let update = "method App\\Policies\\LedgerPolicy::update";
        assert_eq!(
            in_file_uses("app/Http/Controllers/LedgerController.php", &[update]),
            [
                "app/Http/Controllers/LedgerController.php:14 method App\\Policies\\LedgerPolicy::update Typed",
                "app/Http/Controllers/LedgerController.php:15 method App\\Policies\\LedgerPolicy::update Typed",
            ],
            "a Middleware built in a controller's constructor passes its can: string to the middleware's __construct, and so does one built from a class that extends it, authorizing the action whose Ledger $ledger parameter binds the ledger route parameter; the Report built beside them is no middleware"
        );
    }

    #[test]
    fn a_class_side_gate_check_and_a_contract_check_still_resolve() {
        let found = in_file(
            &uses(&["method App\\Policies\\LedgerPolicy::update"]),
            "app/Uses/Abilities.php:",
        );
        assert_eq!(
            found
                .iter()
                .filter(|found| {
                    return found.starts_with("app/Uses/Abilities.php:13")
                        || found.starts_with("app/Uses/Abilities.php:14");
                })
                .cloned()
                .collect::<Vec<String>>(),
            [
                "app/Uses/Abilities.php:13 method App\\Policies\\LedgerPolicy::update Typed",
                "app/Uses/Abilities.php:14 method App\\Policies\\LedgerPolicy::update Typed",
            ],
            "Gate::allows class-side and the Gate contract object-side both reach the policy's update"
        );
    }
}
