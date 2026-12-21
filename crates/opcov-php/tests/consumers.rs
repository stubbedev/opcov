#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod consumers {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request, Resolution, Unknown};

    use crate::fixture::fixture_copy;

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/project");
            return Index::build(&Project::open(&root).unwrap()).unwrap();
        });
    }

    fn uses(request: &str) -> Vec<String> {
        let request: Request = serde_json::from_str(request).unwrap();
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{} {}", found.path, found.line, found.target))
            .collect();
    }

    #[test]
    fn members_are_matched_by_the_receivers_type() {
        let found = uses(
            r#"{"targets": ["method App\\Services\\Report::render", "method App\\Services\\Report::__construct", "constant App\\Services\\Report::LIMIT", "property App\\Services\\Report::title"]}"#,
        );
        assert_eq!(
            found,
            [
                "app/Uses/Receivers.php:15 method App\\Services\\Report::render",
                "app/Uses/Receivers.php:16 method App\\Services\\Report::render",
                "app/Uses/Receivers.php:17 method App\\Services\\Report::render",
                "app/Uses/Receivers.php:19 method App\\Services\\Report::render",
                "app/Uses/Receivers.php:21 method App\\Services\\Report::render",
                "app/Uses/Receivers.php:22 method App\\Services\\Report::__construct",
                "app/Uses/Receivers.php:23 constant App\\Services\\Report::LIMIT",
                "app/Uses/Receivers.php:23 property App\\Services\\Report::title",
            ],
            "the target, a nullable, an inheriting class, a supertype and an unknown receiver reach it; an override and an unrelated class do not"
        );
    }

    #[test]
    fn a_file_is_analysed_only_when_it_names_a_target_as_a_whole_word() {
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Services\\Report::render"], "within": ["app/Uses/Lookalike.php"]}"#,
        )
        .unwrap();
        let search = index().uses(&request);
        assert_eq!(
            (search.analysed, search.uses.len()),
            (0, 0),
            "renderer, prerender and render_all contain render but do not name it"
        );
    }

    #[test]
    fn code_the_framework_calls_is_used_where_it_is_triggered() {
        let found = uses(
            r#"{"targets": ["method App\\Actions\\Publish::handle", "method App\\Jobs\\SendDigest::handle", "method App\\Jobs\\SendDigest::failed", "method App\\Jobs\\PlainHandler::handle", "method App\\Listeners\\PostSubscriber::onPublished"]}"#,
        );
        assert_eq!(
            found,
            [
                "app/Actions/Runs.php:9 method App\\Actions\\Publish::handle via App\\Actions\\Publish",
                "app/Uses/Framework.php:17 method App\\Jobs\\SendDigest::failed",
                "app/Uses/Framework.php:17 method App\\Jobs\\SendDigest::handle",
                "app/Uses/Framework.php:18 method App\\Jobs\\SendDigest::failed",
                "app/Uses/Framework.php:18 method App\\Jobs\\SendDigest::handle",
                "app/Uses/Framework.php:20 method App\\Listeners\\PostSubscriber::onPublished",
                "app/Uses/Framework.php:21 method App\\Listeners\\PostSubscriber::onPublished",
            ],
            "a trait's copy in the target's class, a dispatched job and a created event reach their handlers; a plain class with handle does not"
        );
    }

    #[test]
    fn eloquent_chains_and_model_events_are_typed_through_builders_scopes_and_relations() {
        let found = uses(
            r#"{"targets": ["method App\\Models\\Post::publish", "method App\\Models\\Comment::approve", "method App\\Observers\\PostObserver::created", "method App\\Models\\MakesSlug::bootMakesSlug", "method App\\Listeners\\CommentSubscriber::onCreated"]}"#,
        );
        assert_eq!(
            found,
            [
                "app/Models/Post.php:18 method App\\Models\\MakesSlug::bootMakesSlug",
                "app/Uses/Eloquent.php:12 method App\\Models\\Post::publish",
                "app/Uses/Eloquent.php:13 method App\\Models\\Post::publish",
                "app/Uses/Eloquent.php:14 method App\\Models\\Post::publish",
                "app/Uses/Eloquent.php:15 method App\\Models\\Comment::approve",
                "app/Uses/Eloquent.php:15 method App\\Models\\MakesSlug::bootMakesSlug",
                "app/Uses/Eloquent.php:16 method App\\Models\\Comment::approve",
                "app/Uses/Eloquent.php:16 method App\\Models\\MakesSlug::bootMakesSlug",
                "app/Uses/Eloquent.php:17 method App\\Models\\Comment::approve",
                "app/Uses/Eloquent.php:17 method App\\Models\\MakesSlug::bootMakesSlug",
                "app/Uses/Eloquent.php:18 method App\\Observers\\PostObserver::created",
                "app/Uses/Eloquent.php:19 method App\\Observers\\PostObserver::created",
                "app/Uses/Eloquent.php:20 method App\\Listeners\\CommentSubscriber::onCreated",
                "app/Uses/Eloquent.php:20 method App\\Models\\MakesSlug::bootMakesSlug",
            ],
            "static forwarding to a custom builder, dynamic wheres, query builder mixins, scopes, relation methods and properties all keep the model; an observer, a trait's boot closure and a dispatched event's subscriber fire on their own model's calls only, and the trait's boot method runs wherever the using model is first instantiated: a relation definition, a fetch through a relation and a static call"
        );
    }

    #[test]
    fn a_builder_method_is_used_through_its_models_static_forwarding() {
        let found = uses(r#"{"targets": ["method App\\Models\\PostBuilder::published"]}"#);
        assert_eq!(
            found,
            [
                "app/Uses/Eloquent.php:12 method App\\Models\\PostBuilder::published",
                "app/Uses/Eloquent.php:14 method App\\Models\\PostBuilder::published",
                "app/Uses/Eloquent.php:19 method App\\Models\\PostBuilder::published",
                "app/Uses/Forwarded.php:11 method App\\Models\\PostBuilder::published",
            ],
            "calls on the builder and a static call on the model both reach the builder's method"
        );
    }

    #[test]
    fn facades_aliases_and_commands_resolve_to_their_classes() {
        let found = uses(
            r#"{"targets": ["method App\\Services\\Clock::now", "method App\\Console\\Reindex::handle"]}"#,
        );
        assert_eq!(
            found,
            [
                "app/Uses/Facades.php:14 method App\\Services\\Clock::now",
                "app/Uses/Facades.php:15 method App\\Console\\Reindex::handle",
                "app/Uses/Facades.php:16 method App\\Console\\Reindex::handle",
                "app/Uses/Facades.php:17 method App\\Console\\Reindex::handle",
            ],
            "a facade reaches its container binding, the root alias reaches Artisan, and a command is run by name or class but not by another name"
        );
    }

    #[test]
    fn the_search_can_be_limited_to_paths() {
        let found = uses(
            r#"{"targets": ["method App\\Services\\Report::render"], "within": ["app/Actions"]}"#,
        );
        assert!(
            found.is_empty(),
            "no use of render sits under app/Actions: {found:?}"
        );
    }

    #[test]
    fn a_variable_named_like_a_target_is_no_mention_but_a_static_property_is() {
        let root = fixture_copy("project", "consumers-variables");
        std::fs::write(
            root.join("app/Services/Settings.php"),
            "<?php\n\nnamespace App\\Services;\n\nfinal class Settings\n{\n    public static string $zone = 'UTC';\n}\n",
        )
        .unwrap();
        std::fs::write(
            root.join("app/Uses/Variables.php"),
            "<?php\n\nnamespace App\\Uses;\n\nfinal class Variables\n{\n    public function local(): string\n    {\n        $zone = 'local';\n        return $zone;\n    }\n}\n",
        )
        .unwrap();
        std::fs::write(
            root.join("app/Uses/StaticProperty.php"),
            "<?php\n\nnamespace App\\Uses;\n\nuse App\\Services\\Settings;\n\nfinal class StaticProperty\n{\n    public function read(): string\n    {\n        return Settings:: $zone;\n    }\n}\n",
        )
        .unwrap();
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["property App\\Services\\Settings::zone"], "within": ["app/Uses/Variables.php", "app/Uses/StaticProperty.php"]}"#,
        )
        .unwrap();
        let search = index.uses(&request);
        let found: Vec<String> = search
            .uses
            .iter()
            .map(|found| return format!("{}:{} {}", found.path, found.line, found.target))
            .collect();
        assert_eq!(
            (search.analysed, found),
            (
                1,
                vec![
                    "app/Uses/StaticProperty.php:11 property App\\Services\\Settings::zone"
                        .to_owned()
                ]
            ),
            "the $zone variable leaves Variables.php unanalysed; Settings:: $zone reads the static property"
        );
    }

    #[test]
    fn a_property_read_on_this_resolves_to_the_class_it_runs_in() {
        let root = fixture_copy("project", "consumers-this-property");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Owners")).unwrap();
        write(
            "app/Owners/Account.php",
            "<?php\n\nnamespace App\\Owners;\n\nfinal class Account\n{\n    public int $id = 1;\n}\n",
        );
        write(
            "app/Owners/Other.php",
            "<?php\n\nnamespace App\\Owners;\n\nfinal class Other\n{\n    public ?Account $account = null;\n}\n",
        );
        write(
            "app/Owners/Holder.php",
            "<?php\n\nnamespace App\\Owners;\n\nfinal class Holder\n{\n    private Account $account;\n\n    public function id(): int\n    {\n        return $this->account->id + $this->account->id;\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["property App\\Owners\\Holder::account", "property App\\Owners\\Other::account"], "within": ["app/Owners/Holder.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![(
                "app/Owners/Holder.php:11 property App\\Owners\\Holder::account".to_owned(),
                Resolution::Typed
            )],
            "$this->account in Holder reads Holder::account, never Other::account"
        );
    }

    #[test]
    fn a_repeated_property_read_on_a_typed_variable_stays_its_class() {
        let root = fixture_copy("project", "consumers-repeated-property");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Rows")).unwrap();
        for class in ["Resolved", "Row"] {
            write(
                &format!("app/Rows/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Rows;\n\nfinal readonly class {class}\n{{\n    public function __construct(public int $fileId)\n    {{\n    }}\n}}\n"
                ),
            );
        }
        write(
            "app/Rows/Reader.php",
            "<?php\n\nnamespace App\\Rows;\n\nfinal class Reader\n{\n    public function read(Resolved $resolved): int\n    {\n        $first = $resolved->fileId;\n        return $first + $resolved->fileId;\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["property App\\Rows\\Resolved::fileId", "property App\\Rows\\Row::fileId"], "within": ["app/Rows/Reader.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![
                (
                    "app/Rows/Reader.php:9 property App\\Rows\\Resolved::fileId".to_owned(),
                    Resolution::Typed
                ),
                (
                    "app/Rows/Reader.php:10 property App\\Rows\\Resolved::fileId".to_owned(),
                    Resolution::Typed
                ),
            ],
            "both reads of $resolved->fileId read Resolved::fileId, never Row::fileId"
        );
    }

    #[test]
    fn a_repeated_chained_property_read_binds_every_link_to_its_declared_class() {
        let root = fixture_copy("project", "consumers-repeated-chain");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Chain")).unwrap();
        for (class, properties) in [
            ("Holder", "public Inner $a, public ?Inner $maybe"),
            ("Inner", "public Leaf $b"),
            ("Leaf", "public int $c"),
            (
                "Other",
                "public int $a, public int $b, public int $c, public int $maybe",
            ),
        ] {
            write(
                &format!("app/Chain/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Chain;\n\nfinal readonly class {class}\n{{\n    public function __construct({properties})\n    {{\n    }}\n}}\n"
                ),
            );
        }
        write(
            "app/Chain/Reader.php",
            "<?php\n\nnamespace App\\Chain;\n\nfinal class Reader\n{\n    public function two(Holder $x): Leaf\n    {\n        $first = $x->a->b;\n        return $first === $x->a->b ? $first : $x->a->b;\n    }\n\n    public function three(Holder $x): int\n    {\n        $first = $x->a->b->c;\n        return $first + $x->a->b->c;\n    }\n\n    public function nullable(Holder $x): ?int\n    {\n        $first = $x->maybe?->b?->c;\n        return $first ?? $x->maybe?->b?->c;\n    }\n\n    public function magic(Magic $m): Leaf\n    {\n        $first = $m->inner->b;\n        return $first === $m->inner->b ? $first : $m->inner->b;\n    }\n}\n",
        );
        write(
            "app/Chain/Magic.php",
            "<?php\n\nnamespace App\\Chain;\n\n/**\n * @property-read Inner $inner\n */\nfinal class Magic\n{\n    public function __get(string $name): mixed\n    {\n        return null;\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["property App\\Chain\\Holder::a", "property App\\Chain\\Holder::maybe", "property App\\Chain\\Inner::b", "property App\\Chain\\Leaf::c", "property App\\Chain\\Other::a", "property App\\Chain\\Other::b", "property App\\Chain\\Other::c", "property App\\Chain\\Other::maybe"], "within": ["app/Chain/Reader.php"]}"#,
        )
        .unwrap();
        let mut found: Vec<(String, u32, String, Resolution)> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return (found.path, found.line, found.target, found.resolution))
            .collect();
        found.sort();
        let typed = |line: u32, target: &str| {
            return (
                "app/Chain/Reader.php".to_owned(),
                line,
                format!("property App\\Chain\\{target}"),
                Resolution::Typed,
            );
        };
        assert_eq!(
            found,
            vec![
                typed(9, "Holder::a"),
                typed(9, "Inner::b"),
                typed(10, "Holder::a"),
                typed(10, "Inner::b"),
                typed(15, "Holder::a"),
                typed(15, "Inner::b"),
                typed(15, "Leaf::c"),
                typed(16, "Holder::a"),
                typed(16, "Inner::b"),
                typed(16, "Leaf::c"),
                typed(21, "Holder::maybe"),
                typed(21, "Inner::b"),
                typed(21, "Leaf::c"),
                typed(22, "Holder::maybe"),
                typed(22, "Inner::b"),
                typed(22, "Leaf::c"),
                typed(27, "Inner::b"),
                typed(28, "Inner::b"),
            ],
            "every link of a repeated chain reads its declared class, never Other"
        );
    }

    #[test]
    fn a_class_built_from_a_returned_class_constant_is_typed_by_the_return() {
        let root = fixture_copy("project", "consumers-returned-class");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Made")).unwrap();
        for class in ["Resolved", "Row"] {
            write(
                &format!("app/Made/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Made;\n\nclass {class}\n{{\n    public function __construct(public int $id)\n    {{\n    }}\n}}\n"
                ),
            );
        }
        write(
            "app/Made/Factory.php",
            "<?php\n\nnamespace App\\Made;\n\nclass Factory\n{\n    private static function pick(int $kind): string\n    {\n        return match ($kind) {\n            1 => Resolved::class,\n            default => throw new \\InvalidArgumentException(),\n        };\n    }\n\n    private function held(bool $flag)\n    {\n        $class = $flag ? Resolved::class : (Resolved::class);\n        return $class;\n    }\n\n    public function chosen(): string\n    {\n        return Resolved::class;\n    }\n\n    private function opaque(string $name): string\n    {\n        return $name;\n    }\n\n    public function make(int $kind): array\n    {\n        $picked = self::pick($kind);\n        $held = $this->held(true);\n        $chosen = $this->chosen();\n        $opaque = $this->opaque('x');\n        return [\n            new $picked(1),\n            new $held(1),\n            new $chosen(1),\n            new $opaque(1),\n        ];\n    }\n}\n",
        );
        write(
            "app/Made/Child.php",
            "<?php\n\nnamespace App\\Made;\n\nfinal class Child extends Factory\n{\n    public function chosen(): string\n    {\n        return Row::class;\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Made\\Resolved::__construct", "method App\\Made\\Row::__construct"], "within": ["app/Made/Factory.php"]}"#,
        )
        .unwrap();
        let found: Vec<String> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
        assert_eq!(
            found,
            [
                "app/Made/Factory.php:38 method App\\Made\\Resolved::__construct Typed",
                "app/Made/Factory.php:39 method App\\Made\\Resolved::__construct Typed",
                "app/Made/Factory.php:40 method App\\Made\\Resolved::__construct Typed",
                "app/Made/Factory.php:40 method App\\Made\\Row::__construct Typed",
                "app/Made/Factory.php:41 method App\\Made\\Resolved::__construct Unresolved(Receiver)",
                "app/Made/Factory.php:41 method App\\Made\\Row::__construct Unresolved(Receiver)",
            ],
            "a match, a ternary or a variable of ::class constants gives their classes; an overridable method adds its overrides' classes; \
             a returned parameter leaves the class unknown"
        );
    }

    #[test]
    fn a_receiver_typed_partly_as_any_object_matches_the_rest_by_name() {
        let root = fixture_copy("project", "consumers-open-union");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Pings")).unwrap();
        for class in ["Account", "Other"] {
            write(
                &format!("app/Pings/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Pings;\n\nfinal class {class}\n{{\n    public function ping(): int\n    {{\n        return 1;\n    }}\n}}\n"
                ),
            );
        }
        write(
            "app/Pings/Caller.php",
            "<?php\n\nnamespace App\\Pings;\n\nfinal class Caller\n{\n    /**\n     * @param Account|iterable<mixed> $value\n     */\n    public function call(Account|iterable $value): int\n    {\n        return $value->ping();\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Pings\\Account::ping", "method App\\Pings\\Other::ping"], "within": ["app/Pings/Caller.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![
                (
                    "app/Pings/Caller.php:12 method App\\Pings\\Account::ping".to_owned(),
                    Resolution::Typed
                ),
                (
                    "app/Pings/Caller.php:12 method App\\Pings\\Other::ping".to_owned(),
                    Resolution::Unresolved(Unknown::Receiver)
                ),
            ],
            "Account is proven by the type; the iterable may be any Traversable, so an Other too"
        );
    }

    #[test]
    fn a_class_named_call_binds_to_the_member_its_lookup_finds_and_static_dispatches_late() {
        let root = fixture_copy("project", "consumers-binding");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Binding")).unwrap();
        write(
            "app/Binding/Base.php",
            "<?php\n\nnamespace App\\Binding;\n\nclass Base\n{\n    public const LIMIT = 1;\n\n    public function __construct()\n    {\n    }\n\n    public static function make(): static\n    {\n        return new static();\n    }\n\n    public static function build(): self\n    {\n        return static::make();\n    }\n\n    public function limit(): int\n    {\n        return self::LIMIT;\n    }\n}\n",
        );
        write(
            "app/Binding/Child.php",
            "<?php\n\nnamespace App\\Binding;\n\nfinal class Child extends Base\n{\n    public const LIMIT = 2;\n\n    public function __construct()\n    {\n        parent::__construct();\n    }\n\n    public static function make(): static\n    {\n        return new static();\n    }\n\n    public function own(): int\n    {\n        return self::LIMIT + parent::LIMIT;\n    }\n}\n",
        );
        write(
            "app/Binding/Sibling.php",
            "<?php\n\nnamespace App\\Binding;\n\nfinal class Sibling extends Base\n{\n    public function __construct()\n    {\n        parent::__construct();\n    }\n}\n",
        );
        write(
            "app/Binding/Maker.php",
            "<?php\n\nnamespace App\\Binding;\n\nfinal class Maker\n{\n    public function plain(): Base\n    {\n        return new Base();\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": [
                "method App\\Binding\\Base::__construct", "method App\\Binding\\Child::__construct", "method App\\Binding\\Sibling::__construct",
                "method App\\Binding\\Child::make", "constant App\\Binding\\Base::LIMIT", "constant App\\Binding\\Child::LIMIT"
            ], "within": ["app/Binding"]}"#,
        )
        .unwrap();
        let found: Vec<String> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{} {}", found.path, found.line, found.target))
            .collect();
        assert_eq!(
            found,
            [
                "app/Binding/Base.php:15 method App\\Binding\\Base::__construct",
                "app/Binding/Base.php:15 method App\\Binding\\Child::__construct",
                "app/Binding/Base.php:15 method App\\Binding\\Sibling::__construct",
                "app/Binding/Base.php:20 method App\\Binding\\Child::make",
                "app/Binding/Base.php:25 constant App\\Binding\\Base::LIMIT",
                "app/Binding/Child.php:11 method App\\Binding\\Base::__construct",
                "app/Binding/Child.php:16 method App\\Binding\\Child::__construct",
                "app/Binding/Child.php:21 constant App\\Binding\\Base::LIMIT",
                "app/Binding/Child.php:21 constant App\\Binding\\Child::LIMIT",
                "app/Binding/Maker.php:9 method App\\Binding\\Base::__construct",
                "app/Binding/Sibling.php:9 method App\\Binding\\Base::__construct",
            ],
            "parent:: and new Base bind to Base's constructor alone; new static and static::make reach the overrides; \
             self::LIMIT reads the nearest declaration, Child's own in Child and Base's in Base"
        );
    }

    #[test]
    fn a_receiver_narrowed_by_a_structural_check_stays_its_class() {
        let root = fixture_copy("project", "consumers-narrowed");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Pings")).unwrap();
        for class in ["Account", "Other"] {
            write(
                &format!("app/Pings/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Pings;\n\nclass {class}\n{{\n    public function ping(): int\n    {{\n        return 1;\n    }}\n}}\n"
                ),
            );
        }
        write(
            "app/Pings/Checker.php",
            "<?php\n\nnamespace App\\Pings;\n\nfinal class Checker\n{\n    public function call(Account $value): int\n    {\n        if (method_exists($value, 'extra')) {\n            return $value->ping();\n        }\n        return 0;\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Pings\\Account::ping", "method App\\Pings\\Other::ping"], "within": ["app/Pings/Checker.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![(
                "app/Pings/Checker.php:10 method App\\Pings\\Account::ping".to_owned(),
                Resolution::Typed
            )],
            "method_exists narrows the Account to an Account that has extra, which is still no Other"
        );
    }

    #[test]
    fn a_member_only_the_using_classes_declare_is_typed_in_the_trait_by_them() {
        let root = fixture_copy("project", "consumers-trait-scope");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Columns")).unwrap();
        for class in ["Column", "Other"] {
            write(
                &format!("app/Columns/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Columns;\n\nclass {class}\n{{\n    public function label(): string\n    {{\n        return '';\n    }}\n}}\n"
                ),
            );
        }
        write(
            "app/Columns/Restrained.php",
            "<?php\n\nnamespace App\\Columns;\n\ntrait Restrained\n{\n    public function firstLabel(): string\n    {\n        return $this->columns()->label() . $this->current->label();\n    }\n}\n",
        );
        write(
            "app/Columns/Channel.php",
            "<?php\n\nnamespace App\\Columns;\n\nfinal class Channel\n{\n    use Restrained;\n\n    public Column $current;\n\n    public function columns(): Column\n    {\n        return new Column();\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Columns\\Column::label", "method App\\Columns\\Other::label"], "within": ["app/Columns/Restrained.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![(
                "app/Columns/Restrained.php:9 method App\\Columns\\Column::label".to_owned(),
                Resolution::Typed
            )],
            "columns() and $current exist only on Channel, which uses the trait, and both give a Column"
        );
    }

    #[test]
    fn an_untyped_property_written_only_with_known_types_is_typed_by_them() {
        let root = fixture_copy("project", "consumers-inferred");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Inferred")).unwrap();
        for class in ["Repo", "OtherRepo"] {
            write(
                &format!("app/Inferred/{class}.php"),
                &format!(
                    "<?php\n\nnamespace App\\Inferred;\n\nclass {class}\n{{\n    public function fetch(): int\n    {{\n        return 1;\n    }}\n}}\n"
                ),
            );
        }
        let service = |name: &str, visibility: &str, extra: &str, constructor: &str| {
            return format!(
                "<?php\n\nnamespace App\\Inferred;\n\nclass {name}\n{{\n    {visibility} $repo;\n\n    public function __construct(Repo $repo)\n    {{\n{constructor}        $this->repo = $repo;\n    }}\n\n    public function run(): int\n    {{\n        return $this->repo->fetch();\n    }}\n{extra}}}\n"
            );
        };
        write(
            "app/Inferred/Plain.php",
            &service("Plain", "private", "", ""),
        );
        write(
            "app/Inferred/Swapped.php",
            &service(
                "Swapped",
                "private",
                "\n    public function swap($other): void\n    {\n        $this->repo = $other;\n    }\n",
                "",
            ),
        );
        write(
            "app/Inferred/Dynamic.php",
            &service(
                "Dynamic",
                "private",
                "\n    public function set(string $name, Repo $value): void\n    {\n        $this->{$name} = $value;\n    }\n",
                "",
            ),
        );
        write(
            "app/Inferred/Reassigned.php",
            &service(
                "Reassigned",
                "private",
                "",
                "        $repo = make_repo();\n",
            ),
        );
        write(
            "app/Inferred/Shared.php",
            &service("Shared", "protected", "", ""),
        );
        write(
            "app/Inferred/SharedChild.php",
            "<?php\n\nnamespace App\\Inferred;\n\nfinal class SharedChild extends Shared\n{\n    public function reset(): void\n    {\n        $this->repo = new OtherRepo();\n    }\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Inferred\\Repo::fetch", "method App\\Inferred\\OtherRepo::fetch"], "within": ["app/Inferred"]}"#,
        )
        .unwrap();
        let found: Vec<String> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
        assert_eq!(
            found,
            [
                "app/Inferred/Dynamic.php:16 method App\\Inferred\\OtherRepo::fetch Unresolved(Receiver)",
                "app/Inferred/Dynamic.php:16 method App\\Inferred\\Repo::fetch Unresolved(Receiver)",
                "app/Inferred/Plain.php:16 method App\\Inferred\\Repo::fetch Typed",
                "app/Inferred/Reassigned.php:17 method App\\Inferred\\OtherRepo::fetch Unresolved(Receiver)",
                "app/Inferred/Reassigned.php:17 method App\\Inferred\\Repo::fetch Unresolved(Receiver)",
                "app/Inferred/Shared.php:16 method App\\Inferred\\OtherRepo::fetch Typed",
                "app/Inferred/Shared.php:16 method App\\Inferred\\Repo::fetch Typed",
                "app/Inferred/Swapped.php:16 method App\\Inferred\\OtherRepo::fetch Unresolved(Receiver)",
                "app/Inferred/Swapped.php:16 method App\\Inferred\\Repo::fetch Unresolved(Receiver)",
            ],
            "Plain's $repo is only ever a Repo; Shared's protected $repo is also an OtherRepo in its child; \
             an untyped write, a dynamic write or a reassigned parameter leaves the property untyped"
        );
    }

    #[test]
    fn a_closure_passed_to_a_forwarded_builder_method_gets_the_models_of_the_query() {
        let root = fixture_copy("project", "consumers-forwarded-callable");
        let builder =
            root.join("vendor/laravel/framework/src/Illuminate/Database/Eloquent/Builder.php");
        let stub = std::fs::read_to_string(&builder).unwrap().replace(
            "    public function __call(",
            "    /**\n     * @param callable(Collection<int, TModel>, int): mixed $callback\n     */\n    public function chunk(int $count, callable $callback): bool\n    {\n        return true;\n    }\n\n    public function __call(",
        );
        std::fs::write(&builder, stub).unwrap();
        std::fs::create_dir_all(root.join("app/Chunks")).unwrap();
        std::fs::write(
            root.join("app/Chunks/Press.php"),
            "<?php\n\nnamespace App\\Chunks;\n\nfinal class Press\n{\n    public function publish(): void\n    {\n    }\n}\n",
        )
        .unwrap();
        std::fs::write(
            root.join("app/Chunks/Republish.php"),
            "<?php\n\nnamespace App\\Chunks;\n\nuse App\\Models\\Comment;\n\nfinal class Republish\n{\n    public function run(): void\n    {\n        Comment::chunk(10, function ($comments): void {\n            foreach ($comments as $comment) {\n                $comment->publish();\n            }\n        });\n    }\n}\n",
        )
        .unwrap();
        let comment = root.join("app/Models/Comment.php");
        let model = std::fs::read_to_string(&comment).unwrap();
        let model = model.replacen(
            "\n}\n",
            "\n\n    public function publish(): void\n    {\n    }\n}\n",
            1,
        );
        std::fs::write(&comment, model).unwrap();
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Models\\Comment::publish", "method App\\Models\\Post::publish", "method App\\Chunks\\Press::publish"], "within": ["app/Chunks/Republish.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![(
                "app/Chunks/Republish.php:13 method App\\Models\\Comment::publish".to_owned(),
                Resolution::Typed
            )],
            "Comment::chunk forwards to Builder<Comment>, whose callback takes a collection of Comments, not of any Model"
        );
    }

    #[test]
    fn parent_in_a_trait_resolves_to_the_parent_of_each_using_class() {
        let root = fixture_copy("project", "consumers-trait-parent");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Shapes")).unwrap();
        write(
            "app/Shapes/Base.php",
            "<?php\n\nnamespace App\\Shapes;\n\nclass Base\n{\n    public function toArray(): array\n    {\n        return [];\n    }\n}\n",
        );
        write(
            "app/Shapes/Unrelated.php",
            "<?php\n\nnamespace App\\Shapes;\n\nfinal class Unrelated\n{\n    public function toArray(): array\n    {\n        return [];\n    }\n}\n",
        );
        write(
            "app/Shapes/Camel.php",
            "<?php\n\nnamespace App\\Shapes;\n\ntrait Camel\n{\n    public function toArray(): array\n    {\n        return parent::toArray();\n    }\n}\n",
        );
        write(
            "app/Shapes/Child.php",
            "<?php\n\nnamespace App\\Shapes;\n\nfinal class Child extends Base\n{\n    use Camel;\n}\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Shapes\\Base::toArray", "method App\\Shapes\\Unrelated::toArray"], "within": ["app/Shapes/Camel.php"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        assert_eq!(
            found,
            vec![(
                "app/Shapes/Camel.php:9 method App\\Shapes\\Base::toArray via App\\Shapes\\Child"
                    .to_owned(),
                Resolution::Typed
            )],
            "parent:: in Camel is Base for its user Child, and never Unrelated"
        );
    }

    #[test]
    fn a_private_member_is_used_only_from_its_own_class_and_the_framework_never_calls_it() {
        let root = fixture_copy("project", "consumers-private");
        let write = |path: &str, source: &str| {
            std::fs::write(root.join(path), source).unwrap();
        };
        std::fs::create_dir_all(root.join("app/Hidden")).unwrap();
        write(
            "app/Hidden/Account.php",
            "<?php\n\nnamespace App\\Hidden;\n\nfinal class Account\n{\n}\n",
        );
        write(
            "app/Hidden/Shipped.php",
            "<?php\n\nnamespace App\\Hidden;\n\nfinal class Shipped\n{\n    public function __construct(public Account $account)\n    {\n    }\n}\n",
        );
        write(
            "app/Hidden/Sweeps.php",
            "<?php\n\nnamespace App\\Hidden;\n\ntrait Sweeps\n{\n    public function again(): void\n    {\n        $this->tidy();\n    }\n\n    private function tidy(): void\n    {\n    }\n}\n",
        );
        write(
            "app/Hidden/Subscriber.php",
            "<?php\n\nnamespace App\\Hidden;\n\nfinal class Subscriber\n{\n    use Sweeps;\n\n    private const LIMIT = 3;\n\n    private int $count = 0;\n\n    public function subscribe(): array\n    {\n        return [Shipped::class => 'onShipped'];\n    }\n\n    public function onShipped(Shipped $event): void\n    {\n        $this->sweep($event->account);\n        $this->count = self::LIMIT;\n        $this->tidy();\n    }\n\n    private function sweep(Account $account): void\n    {\n    }\n}\n",
        );
        write(
            "app/Hidden/Events.php",
            "<?php\n\nnamespace App\\Hidden;\n\nuse Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider;\n\nfinal class Events extends EventServiceProvider\n{\n    protected $subscribe = [Subscriber::class];\n}\n",
        );
        write(
            "app/Hidden/Outsider.php",
            "<?php\n\nnamespace App\\Hidden;\n\nfinal class Outsider\n{\n    public function run(Subscriber $subscriber, mixed $any): void\n    {\n        new Shipped(new Account());\n        $subscriber->sweep(new Account());\n        $any->sweep(new Account());\n        $any->tidy();\n        echo Subscriber::LIMIT, $subscriber->count;\n    }\n}\n",
        );
        write(
            "bootstrap/providers.php",
            "<?php\n\nreturn [\n    App\\Providers\\AppServiceProvider::class,\n    App\\Providers\\EventServiceProvider::class,\n    App\\Hidden\\Events::class,\n];\n",
        );
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Hidden\\Subscriber::sweep", "method App\\Hidden\\Subscriber::onShipped", "constant App\\Hidden\\Subscriber::LIMIT", "property App\\Hidden\\Subscriber::count", "method App\\Hidden\\Sweeps::tidy"], "within": ["app/Hidden"]}"#,
        )
        .unwrap();
        let found: Vec<(String, Resolution)> = index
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
        let typed = |text: &str| return (text.to_owned(), Resolution::Typed);
        assert_eq!(
            found,
            vec![
                typed("app/Hidden/Outsider.php:9 method App\\Hidden\\Subscriber::onShipped"),
                typed("app/Hidden/Subscriber.php:20 method App\\Hidden\\Subscriber::sweep"),
                typed("app/Hidden/Subscriber.php:21 constant App\\Hidden\\Subscriber::LIMIT"),
                typed("app/Hidden/Subscriber.php:21 property App\\Hidden\\Subscriber::count"),
                typed("app/Hidden/Subscriber.php:22 method App\\Hidden\\Sweeps::tidy"),
                typed(
                    "app/Hidden/Sweeps.php:9 method App\\Hidden\\Sweeps::tidy via App\\Hidden\\Subscriber"
                ),
            ],
            "a private method, constant and property are reached only from their class, a private trait method from the trait and its user; \
             no receiver outside, typed or unknown, reaches them, and creating the private method's parameter class is no event it listens to"
        );
    }
}

#[cfg(test)]
mod tree {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Changed, FileChange, Index, Project, Query, Request, Tree};

    use crate::fixture::fixture_copy;

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/project");
            return Index::build(&Project::open(&root).unwrap()).unwrap();
        });
    }

    fn change(ranges: Vec<(u32, u32)>, deletions: Vec<u32>) -> Vec<FileChange> {
        return vec![FileChange {
            path: "app/Actions/Runs.php".to_owned(),
            changed: Changed::Parts { ranges, deletions },
        }];
    }

    fn tree(ranges: Vec<(u32, u32)>, deletions: Vec<u32>, depth: u32) -> Tree {
        return index()
            .answer(&Query {
                changes: change(ranges, deletions),
                request: Request::default(),
                depth,
            })
            .tree;
    }

    fn changed(ranges: Vec<(u32, u32)>, deletions: Vec<u32>) -> Vec<String> {
        return tree(ranges, deletions, 0)
            .changed
            .into_iter()
            .map(|member| {
                return format!(
                    "{}:{}-{} {}",
                    member.path, member.first, member.last, member.target
                );
            })
            .collect();
    }

    #[test]
    fn a_change_names_the_members_it_touches() {
        assert_eq!(
            changed(vec![(18, 18)], vec![]),
            ["app/Actions/Runs.php:17-19 method App\\Actions\\Publish::handle"],
            "a line inside the method"
        );
        assert_eq!(
            changed(vec![], vec![18]),
            ["app/Actions/Runs.php:17-19 method App\\Actions\\Publish::handle"],
            "lines deleted inside the method"
        );
        assert!(
            changed(vec![], vec![17]).is_empty(),
            "lines deleted before the method's first line are outside it"
        );
        assert_eq!(
            changed(vec![(9, 18)], vec![]),
            [
                "app/Actions/Runs.php:7-10 method App\\Actions\\Runs::run",
                "app/Actions/Runs.php:17-19 method App\\Actions\\Publish::handle"
            ],
            "a range across two members"
        );
    }

    #[test]
    fn consumers_follow_the_call_graph_through_trait_copies() {
        let consumers: Vec<String> = tree(vec![(18, 18)], vec![], 2)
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
        assert_eq!(
            consumers,
            [
                "1 app/Actions/Runs.php:7-10 method App\\Actions\\Publish::run uses method App\\Actions\\Publish::handle via App\\Actions\\Publish",
                "2 app/Uses/Framework.php:13-22 method App\\Uses\\Framework::run uses method App\\Actions\\Publish::run",
            ],
            "the trait's run is Publish's copy, and its caller is the next level"
        );
    }

    fn written(name: &str, directory: &str, files: &[(&str, &str)]) -> Index {
        let root = fixture_copy("project", name);
        std::fs::create_dir_all(root.join(directory)).unwrap();
        for (path, source) in files {
            std::fs::write(root.join(directory).join(path), source).unwrap();
        }
        return Index::build(&Project::open(&root).unwrap()).unwrap();
    }

    fn resolved_tree(index: &Index, target: &str, within: &str) -> Tree {
        return index
            .answer(&Query {
                changes: Vec::new(),
                request: Request {
                    targets: vec![target.parse().unwrap()],
                    within: vec![within.to_owned()],
                },
                depth: 2,
            })
            .tree;
    }

    fn resolved_consumers(index: &Index, target: &str, within: &str) -> Vec<String> {
        return resolved_tree(index, target, within)
            .consumers
            .iter()
            .map(|consumer| {
                let uses: Vec<&str> = consumer.uses.iter().map(String::as_str).collect();
                return format!(
                    "{} {} {:?} uses {}",
                    consumer.depth,
                    consumer.member.as_deref().unwrap_or("-"),
                    consumer.resolution,
                    uses.join(", ")
                );
            })
            .collect();
    }

    fn unresolved_uses(index: &Index, target: &str, within: &str) -> Vec<String> {
        return resolved_tree(index, target, within)
            .unresolved_uses
            .iter()
            .map(|unresolved| {
                return format!(
                    "{}:{} {} {} {:?}",
                    unresolved.path,
                    unresolved.line,
                    unresolved.member.as_deref().unwrap_or("-"),
                    unresolved.target,
                    unresolved.reason
                );
            })
            .collect();
    }

    #[test]
    fn a_this_call_in_an_inherited_method_confines_its_overrides_to_the_callers_class() {
        let consumers = resolved_consumers(
            index(),
            "method App\\Identities\\OneLoginIdentity::logoutUrl",
            "app/Identities",
        );
        assert_eq!(
            consumers.first().map(String::as_str),
            Some(
                "1 method App\\Identities\\IdentityProvider::validateLogin Dispatched uses method App\\Identities\\OneLoginIdentity::logoutUrl"
            ),
            "the inherited method is the depth-1 consumer of the override it may dispatch to"
        );
        assert!(
            consumers
                .iter()
                .all(|consumer| return !consumer.contains("GoogleIdentity::login")),
            "GoogleIdentity::login runs the inherited validateLogin as a GoogleIdentity, whose own logoutUrl \
             answers, so it is no further consumer: {consumers:?}"
        );
    }

    #[test]
    fn a_base_or_shared_caller_still_reaches_the_override_of_what_it_runs() {
        let consumers = resolved_consumers(
            index(),
            "method App\\Identities\\OneLoginIdentity::logoutUrl",
            "app/Identities",
        );
        let further: Vec<&str> = consumers.iter().skip(1).map(String::as_str).collect();
        assert_eq!(
            further,
            [
                "2 method App\\Identities\\IdentityProvider::recheck Dispatched uses method App\\Identities\\IdentityProvider::validateLogin",
                "2 method App\\Identities\\OneLoginIdentity::relogin Dispatched uses method App\\Identities\\IdentityProvider::validateLogin",
                "2 method App\\Identities\\SharedLogin::authenticate Dispatched uses method App\\Identities\\IdentityProvider::validateLogin",
            ],
            "a non-final caller of the inherited method, the changed subclass itself and a caller holding \
             the abstract base may all run validateLogin as a OneLoginIdentity"
        );
    }

    #[test]
    fn an_inherited_method_the_changed_class_overrides_is_no_consumer() {
        let index = written(
            "tree-overridden-caller",
            "app/Convert",
            &[
                (
                    "ConvertCommon.php",
                    "<?php\n\nnamespace App\\Convert;\n\nclass ConvertCommon\n{\n    public function convert(string $s): string\n    {\n        return $this->convertSource($s);\n    }\n\n    public function convertSource(string $s): string\n    {\n        return $s;\n    }\n}\n",
                ),
                (
                    "Embroidery.php",
                    "<?php\n\nnamespace App\\Convert;\n\nclass Embroidery extends ConvertCommon\n{\n    public function convert(string $s): string\n    {\n        return $this->convertTwoStep($s);\n    }\n\n    public function convertSource(string $s): string\n    {\n        return 'svg';\n    }\n\n    private function convertTwoStep(string $s): string\n    {\n        return $s;\n    }\n}\n",
                ),
                (
                    "Stitched.php",
                    "<?php\n\nnamespace App\\Convert;\n\nfinal class Stitched extends Embroidery\n{\n}\n",
                ),
                (
                    "Plain.php",
                    "<?php\n\nnamespace App\\Convert;\n\nclass Plain extends ConvertCommon\n{\n    public function convertSource(string $s): string\n    {\n        return 'plain';\n    }\n}\n",
                ),
                (
                    "Service.php",
                    "<?php\n\nnamespace App\\Convert;\n\nfinal class Service\n{\n    public function run(ConvertCommon $driver): string\n    {\n        return $driver->convert('a');\n    }\n}\n",
                ),
            ],
        );
        assert_eq!(
            resolved_consumers(
                &index,
                "method App\\Convert\\Embroidery::convertSource",
                "app/Convert"
            ),
            Vec::<String>::new(),
            "Embroidery and every class below it override convert, so ConvertCommon::convert never runs \
             as one and neither it nor Service::run consumes Embroidery::convertSource"
        );
        assert_eq!(
            resolved_consumers(
                &index,
                "method App\\Convert\\Plain::convertSource",
                "app/Convert"
            ),
            [
                "1 method App\\Convert\\ConvertCommon::convert Typed uses method App\\Convert\\Plain::convertSource",
                "2 method App\\Convert\\Service::run Typed uses method App\\Convert\\ConvertCommon::convert",
            ],
            "Plain inherits convert, so the inherited body still reaches Plain's override"
        );
    }

    #[test]
    fn a_call_on_an_unknown_receiver_is_an_unresolved_use_not_a_consumer() {
        let index = written(
            "tree-by-name-call",
            "app/Chain",
            &[
                (
                    "Service.php",
                    "<?php\n\nnamespace App\\Chain;\n\nfinal class Service\n{\n    public function update(array $data): void\n    {\n    }\n}\n",
                ),
                (
                    "Repo.php",
                    "<?php\n\nnamespace App\\Chain;\n\nfinal class Repo\n{\n    /** @return object */\n    public function find()\n    {\n        return new \\stdClass();\n    }\n}\n",
                ),
                (
                    "Unknown.php",
                    "<?php\n\nnamespace App\\Chain;\n\nfinal class Unknown\n{\n    public function store(Repo $repo): void\n    {\n        $repo->find()->update([]);\n    }\n}\n",
                ),
                (
                    "Untyped.php",
                    "<?php\n\nnamespace App\\Chain;\n\nfinal class Untyped\n{\n    public function save($thing): void\n    {\n        $thing->update([]);\n    }\n}\n",
                ),
                (
                    "Typed.php",
                    "<?php\n\nnamespace App\\Chain;\n\nfinal class Typed\n{\n    public function apply(Service $service): void\n    {\n        $service->update([]);\n    }\n}\n",
                ),
                (
                    "Caller.php",
                    "<?php\n\nnamespace App\\Chain;\n\nfinal class Caller\n{\n    public function run(Unknown $unknown, Untyped $untyped, Typed $typed): void\n    {\n        $unknown->store(new Repo());\n        $untyped->save(null);\n        $typed->apply(new Service());\n    }\n}\n",
                ),
            ],
        );
        assert_eq!(
            resolved_consumers(&index, "method App\\Chain\\Service::update", "app/Chain"),
            [
                "1 method App\\Chain\\Typed::apply Typed uses method App\\Chain\\Service::update",
                "2 method App\\Chain\\Caller::run Typed uses method App\\Chain\\Typed::apply",
            ],
            "an @return object and an untyped parameter reach update by name only, so neither store nor save is a consumer and Caller is searched for apply alone"
        );
        assert_eq!(
            unresolved_uses(&index, "method App\\Chain\\Service::update", "app/Chain"),
            [
                "app/Chain/Unknown.php:9 method App\\Chain\\Unknown::store method App\\Chain\\Service::update Receiver",
                "app/Chain/Untyped.php:9 method App\\Chain\\Untyped::save method App\\Chain\\Service::update Receiver",
            ],
            "the calls on an unknown receiver are reported as unresolved uses instead"
        );
    }

    #[test]
    fn a_property_read_on_an_unknown_receiver_is_an_unresolved_use_not_a_consumer() {
        let index = written(
            "tree-by-name-read",
            "app/Labels",
            &[
                (
                    "ByteUnit.php",
                    "<?php\n\nnamespace App\\Labels;\n\nfinal class ByteUnit\n{\n    public function __construct(public readonly string $name)\n    {\n    }\n}\n",
                ),
                (
                    "Row.php",
                    "<?php\n\nnamespace App\\Labels;\n\nfinal class Row\n{\n    public string $name = '';\n}\n",
                ),
                (
                    "Reader.php",
                    "<?php\n\nnamespace App\\Labels;\n\nfinal class Reader\n{\n    public function fromData(ByteUnit $unit): string\n    {\n        return $unit->name;\n    }\n\n    public function fromRow(Row $row): string\n    {\n        return $row->name;\n    }\n\n    public function fromMixed(mixed $value): string\n    {\n        return $value->name;\n    }\n}\n",
                ),
                (
                    "Shows.php",
                    "<?php\n\nnamespace App\\Labels;\n\nfinal class Shows\n{\n    public function data(Reader $reader, ByteUnit $unit): string\n    {\n        return $reader->fromData($unit);\n    }\n\n    public function mixed(Reader $reader): string\n    {\n        return $reader->fromMixed(null);\n    }\n}\n",
                ),
            ],
        );
        assert_eq!(
            resolved_consumers(&index, "property App\\Labels\\ByteUnit::name", "app/Labels"),
            [
                "1 method App\\Labels\\Reader::fromData Typed uses property App\\Labels\\ByteUnit::name",
                "2 method App\\Labels\\Shows::data Typed uses method App\\Labels\\Reader::fromData",
            ],
            "a read on a typed ByteUnit is typed, on a Row it is no use, and on mixed it is no consumer and not followed to its callers"
        );
        assert_eq!(
            unresolved_uses(&index, "property App\\Labels\\ByteUnit::name", "app/Labels"),
            [
                "app/Labels/Reader.php:19 method App\\Labels\\Reader::fromMixed property App\\Labels\\ByteUnit::name Receiver"
            ],
            "the read on mixed is reported as an unresolved use"
        );
    }

    const ATTRIBUTES: &str = "<?php\n\nnamespace App\\Models;\n\nclass Usergroup\n{\n    protected $attributes = [\n        'show_brand_section' => false,\n        'direct_login_token' => null,\n        'allow_ai_assistant' => false,\n    ];\n\n    protected string $connection = 'mysql';\n\n    public function getShowBrandSectionAttribute(): bool\n    {\n        return $this->attributes['show_brand_section'] ?? false;\n    }\n\n    public function getDirectLoginTokenAttribute(): ?string\n    {\n        return $this->attributes['direct_login_token'] ?? null;\n    }\n\n    public function getAllowAiAssistantAttribute(): bool\n    {\n        return $this->attributes['allow_ai_assistant'] ?? false;\n    }\n\n    public function getAllAttributes(): array\n    {\n        return $this->attributes;\n    }\n\n    public function getByKeyAttribute(string $key): mixed\n    {\n        return $this->attributes[$key] ?? null;\n    }\n\n    public function getConnectionAttribute(): string\n    {\n        return $this->connection;\n    }\n}\n";

    fn line_of(source: &str, needle: &str) -> u32 {
        let offset = source.find(needle).unwrap();
        let before = source.get(..offset).unwrap();
        return u32::try_from(before.matches('\n').count().checked_add(1).unwrap()).unwrap();
    }

    #[test]
    fn a_literal_key_read_follows_only_a_change_to_that_key() {
        let index = written(
            "tree-array-keys",
            "app/Models",
            &[("Usergroup.php", ATTRIBUTES)],
        );
        let consumers = |ranges: Vec<(u32, u32)>, deletions: Vec<u32>| -> Vec<String> {
            return index
                .answer(&Query {
                    changes: vec![FileChange {
                        path: "app/Models/Usergroup.php".to_owned(),
                        changed: Changed::Parts { ranges, deletions },
                    }],
                    request: Request::default(),
                    depth: 1,
                })
                .tree
                .consumers
                .iter()
                .filter_map(|consumer| return consumer.member.clone())
                .collect();
        };
        let key = |needle: &str| return line_of(ATTRIBUTES, needle);
        let named = |name: &str| return format!("method App\\Models\\Usergroup::{name}");
        let allowed = key("'allow_ai_assistant' => false,");
        assert_eq!(
            consumers(vec![(allowed, allowed)], vec![]),
            [
                named("getAllowAiAssistantAttribute"),
                named("getAllAttributes"),
                named("getByKeyAttribute"),
            ],
            "changing one entry reaches the accessor reading that key and the whole-array and dynamic-key reads, no other key's accessor"
        );
        let brand = key("'show_brand_section' => false,");
        assert_eq!(
            consumers(vec![(brand, allowed)], vec![]),
            [
                named("getShowBrandSectionAttribute"),
                named("getDirectLoginTokenAttribute"),
                named("getAllowAiAssistantAttribute"),
                named("getAllAttributes"),
                named("getByKeyAttribute"),
            ],
            "a hunk covering several entries names each of them"
        );
        let open = key("protected $attributes = [");
        let close = key("];");
        assert_eq!(
            consumers(vec![(open, close)], vec![]),
            [
                named("getShowBrandSectionAttribute"),
                named("getDirectLoginTokenAttribute"),
                named("getAllowAiAssistantAttribute"),
                named("getAllAttributes"),
                named("getByKeyAttribute"),
            ],
            "a hunk leaving the entries reaches every read"
        );
        assert_eq!(
            consumers(vec![], vec![allowed]),
            [
                named("getShowBrandSectionAttribute"),
                named("getDirectLoginTokenAttribute"),
                named("getAllowAiAssistantAttribute"),
                named("getAllAttributes"),
                named("getByKeyAttribute"),
            ],
            "a deletion inside the declaration names no key, so every read stays a consumer"
        );
        let connection = key("protected string $connection = 'mysql';");
        assert_eq!(
            consumers(vec![(connection, connection)], vec![]),
            [named("getConnectionAttribute")],
            "a property whose default is no array literal keeps every one of its reads"
        );
    }
}
