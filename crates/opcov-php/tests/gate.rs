#[cfg(test)]
mod gate {
    use std::collections::BTreeMap;
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::blade::{
        ClassShape, Components, Directives, EchoFormat, Entry, Environment, Lookup, ShortOpenTag,
        Stringables, Views, compile,
    };
    use opcov_php::{Index, Overlaid, Project, Request, RouteTable, Routes, Target};

    const CHECKS: &str = "app/Uses/Checks.php";
    const ROUTES: &str = "app/Uses/Routes.php";
    const POST_POLICY: &str = "App\\Policies\\PostPolicy";
    const REPORT_POLICY: &str = "App\\Policies\\ReportPolicy";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/gate");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap()).unwrap();
        });
    }

    fn request(within: &str, targets: &[String]) -> Request {
        return Request {
            targets: targets
                .iter()
                .map(|target| return format!("method {target}").parse().unwrap())
                .collect(),
            within: vec![within.to_owned()],
        };
    }

    fn listed(index: &Index, within: &str, targets: &[String]) -> Vec<String> {
        return index
            .uses(&request(within, targets))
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

    fn uses(within: &str, target: &str) -> Vec<String> {
        return listed(index(), within, &[target.to_owned()]);
    }

    fn expected(path: &str, target: &str, lines: &[(u32, &str)]) -> Vec<String> {
        return lines
            .iter()
            .map(|(line, resolution)| return format!("{path}:{line} method {target} {resolution}"))
            .collect();
    }

    fn method(class: &str, name: &str) -> String {
        return format!("{class}::{name}");
    }

    fn in_file(found: Vec<String>, path: &str) -> Vec<String> {
        return found
            .into_iter()
            .filter(|found| return found.starts_with(&format!("{path}:")))
            .collect();
    }

    #[test]
    fn a_check_reaches_the_policy_method_for_the_subjects_class() {
        let update = method(POST_POLICY, "update");
        assert_eq!(
            in_file(uses("app/Uses", &update), CHECKS),
            expected(
                CHECKS,
                &update,
                &[
                    (20, "Typed"),
                    (29, "Unresolved(Name)"),
                    (30, "Unresolved(Receiver)")
                ]
            ),
            "Gate::getPolicyFor guesses App\\Policies\\PostPolicy for App\\Models\\Post; a Draft, which only extends Post, has no policy of its own; an unknown ability or subject is checked by name"
        );
        let publish = method(POST_POLICY, "publishDraft");
        assert_eq!(
            in_file(uses("app/Uses", &publish), CHECKS),
            expected(CHECKS, &publish, &[(21, "Typed"), (29, "Unresolved(Name)")]),
            "formatAbilityToMethod camel-cases an ability with a dash, and Authorizable::can checks through the gate"
        );
        let create = method(POST_POLICY, "create");
        assert_eq!(
            in_file(uses("app/Uses", &create), CHECKS),
            expected(CHECKS, &create, &[(29, "Unresolved(Name)"), (36, "Typed")]),
            "a class-string subject names the policy as an instance does"
        );
        let view = method(POST_POLICY, "view");
        assert_eq!(
            in_file(uses("app/Uses", &view), CHECKS),
            expected(CHECKS, &view, &[(28, "Typed"), (29, "Unresolved(Name)")]),
            "Gate::any checks each listed ability"
        );
    }

    #[test]
    fn explicit_attributed_and_conventional_policies_are_found_in_laravels_order() {
        let cases = [
            (
                "App\\Policies\\CommentRules::update",
                vec![(22, "Typed"), (27, "Typed"), (30, "Unresolved(Receiver)")],
            ),
            (
                "App\\Policies\\Blog\\ArticlePolicy::view",
                vec![(23, "Typed")],
            ),
            (
                "App\\Policies\\TagRules::update",
                vec![(24, "Typed"), (30, "Unresolved(Receiver)")],
            ),
            (
                "App\\Policies\\VideoRules::update",
                vec![(25, "Typed"), (30, "Unresolved(Receiver)")],
            ),
            ("App\\Policies\\SongPolicy::export", vec![(32, "Typed")]),
        ];
        for (target, lines) in cases {
            assert_eq!(
                in_file(uses("app/Uses", target), CHECKS),
                expected(CHECKS, target, &lines),
                "#[UsePolicy] on the model or a parent, the Models-to-Policies guess for a nested model, AuthServiceProvider::$policies and Gate::policy each name a policy for {target}"
            );
        }
    }

    #[test]
    fn a_defined_ability_reaches_its_callback_unless_a_policy_takes_the_check() {
        let cases = [
            ("export", vec![(29, "Unresolved(Name)"), (31, "Typed")]),
            ("download", vec![(29, "Unresolved(Name)"), (33, "Typed")]),
            ("view", vec![(29, "Unresolved(Name)"), (34, "Typed")]),
            (
                "__invoke",
                vec![
                    (29, "Unresolved(Name)"),
                    (30, "Unresolved(Receiver)"),
                    (35, "Typed"),
                ],
            ),
        ];
        for (name, lines) in cases {
            let target = method(REPORT_POLICY, name);
            assert_eq!(
                in_file(uses("app/Uses", &target), CHECKS),
                expected(CHECKS, &target, &lines),
                "Gate::define with a callback array, a Class@method string or an invokable class, and Gate::resource, register {name}; SongPolicy::export takes the check for a Song first, and an untyped argument passed as `mixed` may itself be an invokable object"
            );
        }
    }

    #[test]
    fn before_methods_and_gate_callbacks_run_around_the_checks_they_precede() {
        let before = method(POST_POLICY, "before");
        assert_eq!(
            in_file(uses("app/Uses", &before), CHECKS),
            expected(
                CHECKS,
                &before,
                &[
                    (20, "Typed"),
                    (21, "Typed"),
                    (28, "Typed"),
                    (29, "Unresolved(Name)"),
                    (30, "Unresolved(Receiver)"),
                    (36, "Typed")
                ]
            ),
            "resolvePolicyCallback runs the policy's before when the policy has the ability's method"
        );
        let report = method(REPORT_POLICY, "before");
        assert_eq!(
            in_file(uses("app/Uses", &report), CHECKS),
            expected(
                CHECKS,
                &report,
                &[
                    (29, "Unresolved(Name)"),
                    (31, "Typed"),
                    (33, "Typed"),
                    (34, "Typed"),
                    (35, "Typed")
                ]
            ),
            "buildAbilityCallback runs the before of a class named by a string callback"
        );
        let every: Vec<(u32, &str)> = (20..=36).map(|line| return (line, "Typed")).collect();
        for target in ["App\\Auth\\Audit::inspect", "App\\Auth\\Audit::record"] {
            assert_eq!(
                in_file(uses("app/Uses", target), CHECKS),
                expected(CHECKS, target, &every),
                "Gate::raw calls every before and after callback, registered on the facade or on an injected gate, for each check"
            );
        }
    }

    #[test]
    fn route_abilities_name_the_policy_through_the_can_middleware() {
        let found = listed(
            index(),
            "app/Uses",
            &[
                method(POST_POLICY, "update"),
                method(POST_POLICY, "create"),
                method(POST_POLICY, "viewAny"),
            ],
        );
        assert_eq!(
            in_file(found, ROUTES),
            [
                "app/Uses/Routes.php:12 method App\\Policies\\PostPolicy::update Unresolved(Receiver)",
                "app/Uses/Routes.php:13 method App\\Policies\\PostPolicy::create Typed",
                "app/Uses/Routes.php:14 method App\\Policies\\PostPolicy::viewAny Typed",
            ],
            "Route::can and a can: middleware pass a fully qualified model class to Authorize; a route parameter name is bound to a model opcov does not see at the call"
        );
    }

    #[test]
    fn controller_authorization_guesses_abilities_from_the_resource_map() {
        let targets: Vec<String> = [
            "viewAny",
            "view",
            "create",
            "update",
            "delete",
            "publishDraft",
        ]
        .iter()
        .map(|name| return method(POST_POLICY, name))
        .collect();
        let found: Vec<String> = listed(index(), "app/Http/Controllers", &targets)
            .into_iter()
            .filter(|found| {
                return !found.starts_with("app/Http/Controllers/ArticleController.php:")
                    && !found.starts_with("app/Http/Controllers/ConstructedController.php:");
            })
            .collect();
        assert_eq!(
            found,
            [
                "app/Http/Controllers/PostController.php:15 method App\\Policies\\PostPolicy::view Typed",
                "app/Http/Controllers/PostController.php:20 method App\\Policies\\PostPolicy::create Typed",
                "app/Http/Controllers/PostController.php:25 method App\\Policies\\PostPolicy::update Typed",
                "app/Http/Controllers/RenamedController.php:15 method App\\Policies\\PostPolicy::publishDraft Typed",
                "app/Http/Controllers/RenamedController.php:20 method App\\Policies\\PostPolicy::publishDraft Typed",
                "app/Http/Controllers/ResourceController.php:15 method App\\Policies\\PostPolicy::create Typed",
                "app/Http/Controllers/ResourceController.php:15 method App\\Policies\\PostPolicy::delete Typed",
                "app/Http/Controllers/ResourceController.php:15 method App\\Policies\\PostPolicy::update Typed",
                "app/Http/Controllers/ResourceController.php:15 method App\\Policies\\PostPolicy::view Typed",
                "app/Http/Controllers/ResourceController.php:15 method App\\Policies\\PostPolicy::viewAny Typed",
            ],
            "authorize with a model guesses the ability from the calling method through resourceAbilityMap, and authorizeResource checks every ability of the map, the controller's own map when it overrides it"
        );
    }

    #[test]
    fn controller_middleware_checks_the_policy_of_the_actions_bound_model() {
        let targets: Vec<String> = ["view", "update", "delete", "before"]
            .iter()
            .map(|name| return method(POST_POLICY, name))
            .collect();
        let mut found = listed(
            index(),
            "app/Http/Controllers/ArticleController.php",
            &targets,
        );
        found.extend(listed(
            index(),
            "app/Http/Controllers/ConstructedController.php",
            &targets,
        ));
        assert_eq!(
            found,
            [
                "app/Http/Controllers/ArticleController.php:14 method App\\Policies\\PostPolicy::before Typed",
                "app/Http/Controllers/ArticleController.php:14 method App\\Policies\\PostPolicy::update Typed",
                "app/Http/Controllers/ArticleController.php:17 method App\\Policies\\PostPolicy::before Typed",
                "app/Http/Controllers/ArticleController.php:17 method App\\Policies\\PostPolicy::delete Typed",
                "app/Http/Controllers/ConstructedController.php:12 method App\\Policies\\PostPolicy::before Typed",
                "app/Http/Controllers/ConstructedController.php:12 method App\\Policies\\PostPolicy::view Typed",
            ],
            "a can: string HasMiddleware::middleware() returns, a Middleware object built there and $this->middleware() in a constructor authorize the controller's actions, whose Post $post parameter binds the post route parameter"
        );
    }

    #[test]
    fn an_unknown_receiver_checks_an_ability_only_with_evidence_that_it_is_one() {
        let found = listed(
            index(),
            "app/Uses/Noise.php",
            &[
                method(POST_POLICY, "update"),
                method(REPORT_POLICY, "export"),
                "App\\Auth\\Audit::inspect".to_owned(),
            ],
        );
        assert_eq!(
            found,
            [
                "app/Uses/Noise.php:13 method App\\Auth\\Audit::inspect Unresolved(Receiver)",
                "app/Uses/Noise.php:13 method App\\Policies\\ReportPolicy::export Unresolved(Receiver)",
                "app/Uses/Noise.php:14 method App\\Auth\\Audit::inspect Unresolved(Receiver)",
                "app/Uses/Noise.php:14 method App\\Policies\\PostPolicy::update Unresolved(Name)",
                "app/Uses/Noise.php:14 method App\\Policies\\ReportPolicy::export Unresolved(Name)",
            ],
            "check and any on an unknown object with an unknown argument are no ability checks; a literal defined ability or a method only the gate has (allows) keeps the check by name"
        );
    }

    const LISTED: &str = r#"[
        {"domain": null, "method": "PUT", "uri": "posts/{post}", "name": null, "action": "App\\Http\\Controllers\\PostController@edit", "middleware": ["Illuminate\\Auth\\Middleware\\Authorize:update,post"]},
        {"domain": null, "method": "POST", "uri": "posts", "name": null, "action": "App\\Http\\Controllers\\PostController@store", "middleware": ["Illuminate\\Auth\\Middleware\\Authorize:create,App\\Models\\Post"]},
        {"domain": null, "method": "GET|HEAD", "uri": "reports", "name": null, "action": "Closure", "middleware": ["Illuminate\\Auth\\Middleware\\Authorize:export"]}
    ]"#;

    #[test]
    fn the_route_table_enters_what_the_authorize_middleware_checks() {
        let project = Project::open(&root()).unwrap();
        let table = RouteTable::new(
            &Routes::parse(LISTED.as_bytes()).unwrap(),
            &project,
            index(),
        )
        .unwrap();
        let entering = |target: &str| {
            let target: Target = format!("method {target}").parse().unwrap();
            return table
                .entering(&target)
                .iter()
                .map(|entry| return format!("{} {}", entry.route, entry.runs))
                .collect::<Vec<String>>();
        };
        assert_eq!(
            entering(&method(POST_POLICY, "update")),
            ["PUT posts/{post} ability update"],
            "the post parameter is bound to the action's Post $post, whose policy has update"
        );
        assert_eq!(
            entering(&method(POST_POLICY, "create")),
            ["POST posts ability create"],
            "a fully qualified model names the policy directly"
        );
        assert_eq!(
            entering(&method(POST_POLICY, "before")),
            [
                "POST posts ability create",
                "PUT posts/{post} ability update"
            ],
            "the policy's before runs ahead of each policy method"
        );
        assert_eq!(
            entering(&method(REPORT_POLICY, "export")),
            ["GET|HEAD reports ability export"],
            "an ability without a model runs its Gate::define callback"
        );
        assert_eq!(
            entering("App\\Auth\\Audit::inspect"),
            [
                "GET|HEAD reports ability export",
                "POST posts ability create",
                "PUT posts/{post} ability update",
            ],
            "every check runs the gate's before callbacks"
        );
    }

    struct NoLookup;

    impl Lookup for NoLookup {
        fn class(&self, _: &str) -> Option<ClassShape> {
            return None;
        }

        fn entry(&self, _: &Path) -> Option<Entry> {
            return None;
        }

        fn contents(&self, _: &Path) -> Option<String> {
            return None;
        }
    }

    #[test]
    fn compiled_blade_can_directives_check_through_the_gate() {
        let environment = Environment {
            base_path: root().display().to_string(),
            views: Views::new(Vec::new()),
            components: Components::new("App\\"),
            directives: Directives::default(),
            echo: EchoFormat::Escaped,
            stringables: Stringables::Absent,
            short_open_tag: ShortOpenTag::Disabled,
            livewire: None,
        };
        let compiled = compile(
            "@can('update', \\App\\Models\\Post::class)\nedit\n@endcan\n@canany(['view', 'delete'], \\App\\Models\\Post::class)\nread\n@endcanany\n",
            None,
            &environment,
            &NoLookup,
        )
        .unwrap();
        let abilities: Vec<Vec<String>> = compiled
            .references()
            .abilities
            .iter()
            .map(|ability| return ability.abilities.clone())
            .collect();
        assert_eq!(
            abilities,
            [
                vec!["update".to_owned()],
                vec!["view".to_owned(), "delete".to_owned()]
            ],
            "the compiler reports the literal abilities it compiled"
        );
        let project = Project::open(&root()).unwrap().overlaid(BTreeMap::from([(
            PathBuf::from("app/Views/compiled.php"),
            Overlaid::Contents(compiled.php().as_bytes().to_vec()),
        )]));
        let index = Index::build(&project).unwrap();
        let targets: Vec<String> = ["update", "view", "delete", "create"]
            .iter()
            .map(|name| return method(POST_POLICY, name))
            .collect();
        assert_eq!(
            listed(&index, "app/Views", &targets),
            [
                "app/Views/compiled.php:1 method App\\Policies\\PostPolicy::update Typed",
                "app/Views/compiled.php:4 method App\\Policies\\PostPolicy::delete Typed",
                "app/Views/compiled.php:4 method App\\Policies\\PostPolicy::view Typed",
            ],
            "@can compiles to a check on app(Gate::class) and @canany to any, which reach the policy methods of the subject"
        );
    }
}
