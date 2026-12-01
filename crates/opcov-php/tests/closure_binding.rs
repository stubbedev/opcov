#[cfg(test)]
mod closure_binding {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/closure_binding");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap().with_development()).unwrap();
        });
    }

    fn uses(target: &str) -> Vec<String> {
        let request = Request {
            targets: vec![target.parse().unwrap()],
            within: vec![
                "app".to_owned(),
                "database".to_owned(),
                "routes".to_owned(),
                "tests".to_owned(),
            ],
        };
        let mut found: Vec<String> = index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return format!("{}:{} {:?}", found.path, found.line, found.resolution);
            })
            .collect();
        found.sort();
        return found;
    }

    const PROVIDER: &str = "app/Providers/AppServiceProvider.php";

    fn at(lines: &[(&str, u32, &str)]) -> Vec<String> {
        let mut expected: Vec<String> = lines
            .iter()
            .map(|(path, line, resolution)| return format!("{path}:{line} {resolution}"))
            .collect();
        expected.sort();
        return expected;
    }

    #[test]
    fn a_macro_closure_runs_as_the_macroable_class() {
        assert_eq!(
            uses("method Illuminate\\Support\\Collection::getArrayableItems"),
            at(&[(PROVIDER, 24, "Typed")]),
        );
    }

    #[test]
    fn a_closure_bound_elsewhere_reads_the_bound_class_not_the_one_it_is_written_in() {
        assert_eq!(
            uses("property Illuminate\\Support\\Collection::items"),
            at(&[
                (PROVIDER, 24, "Typed"),
                (PROVIDER, 54, "Typed"),
                (PROVIDER, 61, "Unresolved(Receiver)"),
                ("app/Support/CollectionMixin.php", 10, "Typed"),
                ("app/Support/helpers.php", 8, "Typed"),
            ]),
            "a macro, Closure::bind and a mixin's returned closure run as the collection; an \
             undecidable bindTo may run as anything"
        );
        assert_eq!(
            uses("property App\\Providers\\AppServiceProvider::items"),
            at(&[
                (PROVIDER, 31, "Typed"),
                (PROVIDER, 37, "Typed"),
                (PROVIDER, 61, "Unresolved(Receiver)"),
            ]),
            "an unbound directive and a queue connector keep the provider as $this"
        );
    }

    #[test]
    fn a_bound_blade_directive_runs_as_the_compiler() {
        assert_eq!(
            uses("method Illuminate\\View\\Compilers\\BladeCompiler::stripParentheses"),
            at(&[(PROVIDER, 28, "Typed")]),
        );
    }

    #[test]
    fn a_manager_driver_closure_runs_as_the_manager() {
        assert_eq!(
            uses("method Illuminate\\Cache\\CacheManager::getConfig"),
            at(&[(PROVIDER, 34, "Typed")]),
        );
    }

    #[test]
    fn a_closure_command_runs_as_a_closure_command() {
        assert_eq!(
            uses("method Illuminate\\Console\\Command::line"),
            at(&[("routes/console.php", 6, "Typed")]),
        );
    }

    #[test]
    fn a_called_closure_runs_as_its_object() {
        assert_eq!(
            uses("method Illuminate\\Database\\Eloquent\\Factories\\Factory::modelName"),
            at(&[(PROVIDER, 58, "Typed")]),
        );
    }

    #[test]
    fn a_factory_state_closure_has_the_factory_as_this() {
        assert_eq!(
            uses("method Database\\Factories\\UserFactory::definition"),
            at(&[("app/Uses/Seeds.php", 12, "Typed")]),
        );
    }

    #[test]
    fn a_temporary_url_callback_runs_as_the_adapter_and_unresolved_when_the_disk_is_unknown() {
        assert_eq!(
            uses("method Illuminate\\Filesystem\\FilesystemAdapter::concatPathToUrl"),
            at(&[
                (PROVIDER, 40, "Unresolved(Receiver)"),
                (PROVIDER, 47, "Typed")
            ]),
        );
    }

    #[test]
    fn self_names_the_kept_scope_and_static_the_bound_object() {
        let owner = "app/Support/Owner.php";
        assert_eq!(
            uses("method App\\Support\\Owner::label"),
            at(&[(owner, 15, "Typed")])
        );
        assert_eq!(
            uses("method App\\Support\\Helper::label"),
            at(&[(owner, 15, "Typed")])
        );
        assert_eq!(
            uses("method App\\Support\\Helper::name"),
            at(&[(owner, 15, "Typed")])
        );
    }

    #[test]
    fn a_function_registering_a_macro_is_reached_through_the_macro() {
        assert_eq!(
            uses("function register_macros"),
            at(&[("app/Uses/Macros.php", 11, "Typed")]),
        );
    }

    #[test]
    fn pest_test_and_hook_closures_run_as_the_test_case() {
        let test = "tests/Feature/ExampleTest.php";
        assert_eq!(
            uses("method Tests\\TestCase::signIn"),
            at(&[(test, 4, "Typed"), (test, 12, "Typed"), (test, 15, "Typed")]),
            "describe runs its closure unbound, at the file's top level"
        );
        assert_eq!(
            uses("method Tests\\TestCase::boot"),
            at(&[(test, 8, "Typed")])
        );
        assert_eq!(
            uses("property Tests\\TestCase::secret"),
            Vec::<String>::new(),
            "a Pest closure runs in a generated subclass, which cannot see the TestCase's privates"
        );
    }
}
