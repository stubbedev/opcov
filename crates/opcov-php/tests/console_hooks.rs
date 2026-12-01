#[cfg(test)]
mod console_hooks {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/console_hooks");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap().with_development()).unwrap();
        });
    }

    fn uses(targets: &[&str]) -> Vec<String> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec![
                "routes".to_owned(),
                "app/Uses".to_owned(),
                "tests".to_owned(),
            ],
        };
        return index()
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
    }

    fn methods(class: &str, names: &[&str]) -> Vec<String> {
        return names
            .iter()
            .map(|name| return format!("method {class}::{name}"))
            .collect();
    }

    fn found(targets: &[String]) -> Vec<String> {
        let targets: Vec<&str> = targets.iter().map(String::as_str).collect();
        return uses(&targets);
    }

    fn at(location: &str, class: &str, names: &[&str]) -> Vec<String> {
        let mut found: Vec<String> = names
            .iter()
            .map(|name| return format!("{location} method {class}::{name} Typed"))
            .collect();
        found.sort();
        return found;
    }

    const LIFECYCLE: [&str; 8] = [
        "handle",
        "isHidden",
        "initialize",
        "interact",
        "isolatableId",
        "isolationLockExpiresAt",
        "promptForMissingArgumentsUsing",
        "afterPromptingForMissingArguments",
    ];

    #[test]
    fn an_invokable_command_runs_its_invoke_method() {
        assert_eq!(
            found(&methods("App\\Console\\Commands\\Invoked", &["__invoke"])),
            at(
                "routes/console.php:16",
                "App\\Console\\Commands\\Invoked",
                &["__invoke"]
            ),
        );
    }

    #[test]
    fn artisan_in_a_test_runs_the_command_and_every_lifecycle_hook_laravel_calls() {
        let mut targets = methods("App\\Console\\Commands\\Lifecycle", &LIFECYCLE);
        targets.extend(methods(
            "App\\Console\\Commands\\Lifecycle",
            &["__invoke", "summary"],
        ));
        assert_eq!(
            found(&targets),
            at(
                "tests/Feature/CommandsTest.php:11",
                "App\\Console\\Commands\\Lifecycle",
                &LIFECYCLE
            ),
            "__invoke is not run beside handle and a helper is no hook"
        );
    }

    #[test]
    fn isolation_and_prompt_hooks_need_their_contracts() {
        assert_eq!(
            found(&methods(
                "App\\Console\\Commands\\Plain",
                &["handle", "isolatableId", "promptForMissingArgumentsUsing"],
            )),
            at(
                "tests/Feature/CommandsTest.php:12",
                "App\\Console\\Commands\\Plain",
                &["handle"]
            ),
        );
    }

    #[test]
    fn model_prune_and_prune_calls_reach_the_prunable_hooks() {
        assert_eq!(
            found(
                &[
                    methods("App\\Models\\Post", &["prunable", "pruning"]),
                    methods("App\\Models\\Visit", &["prunable", "pruning"]),
                ]
                .concat()
            ),
            [
                "app/Uses/Prunes.php:12 method App\\Models\\Post::prunable Typed",
                "app/Uses/Prunes.php:12 method App\\Models\\Post::pruning Typed",
                "app/Uses/Prunes.php:13 method App\\Models\\Visit::prunable Typed",
                "app/Uses/Prunes.php:14 method App\\Models\\Post::pruning Typed",
                "routes/console.php:15 method App\\Models\\Post::prunable Typed",
                "routes/console.php:15 method App\\Models\\Post::pruning Typed",
                "routes/console.php:15 method App\\Models\\Visit::prunable Typed",
            ],
            "a mass-prunable model deletes in bulk and never calls pruning"
        );
    }

    #[test]
    fn a_scheduled_job_class_runs_its_handle() {
        assert_eq!(
            found(&methods("App\\Jobs\\Nightly", &["handle"])),
            at("routes/console.php:14", "App\\Jobs\\Nightly", &["handle"]),
        );
    }

    #[test]
    fn closure_commands_and_scheduled_closures_use_what_their_bodies_call() {
        assert_eq!(
            found(&methods("App\\Services\\Report", &["run", "stats"])),
            [
                "routes/console.php:10 method App\\Services\\Report::run Typed",
                "routes/console.php:13 method App\\Services\\Report::stats Typed",
            ],
        );
    }
}
