#[cfg(test)]
mod protected_members {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    const REPORT: &str = "App\\Console\\Commands\\Report";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/protected_members");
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
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
        found.sort();
        return found;
    }

    #[test]
    fn a_protected_property_is_read_only_inside_its_hierarchy() {
        let target = format!("property {REPORT}::description");
        assert_eq!(
            uses(&target),
            [
                format!("app/Console/Commands/BaseCommand.php:11 {target} Typed"),
                format!("app/Console/Commands/DetailedReport.php:11 {target} Typed"),
                format!("app/Console/Commands/DetailedReport.php:16 {target} Unresolved(Receiver)"),
                format!("routes/console.php:5 {target} Typed"),
                format!("tests/Feature/ReportTest.php:11 {target} Typed"),
            ],
            "an ancestor and a subclass read it, an unknown receiver inside the hierarchy may be \
             one, Laravel's constructor reads it whenever the command runs, and no unrelated \
             model, function or migration can"
        );
    }

    #[test]
    fn the_properties_laravel_configures_a_command_from_run_with_the_command() {
        let signature = format!("property {REPORT}::signature");
        assert_eq!(
            uses(&signature),
            [format!("routes/console.php:5 {signature} Typed")],
            "a subclass declaring its own signature does not read this one"
        );
        for property in ["help", "hidden", "aliases"] {
            let target = format!("property {REPORT}::{property}");
            assert_eq!(
                uses(&target),
                [
                    format!("routes/console.php:5 {target} Typed"),
                    format!("tests/Feature/ReportTest.php:11 {target} Typed"),
                ],
                "{property} is read by the constructor of the command and of every subclass \
                 inheriting it"
            );
        }
        let name = "property App\\Console\\Commands\\Exclusive::name";
        assert_eq!(uses(name), [format!("routes/console.php:6 {name} Typed")]);
    }

    #[test]
    fn isolation_is_read_only_from_an_isolatable_command() {
        let exclusive = "property App\\Console\\Commands\\Exclusive::isolated";
        assert_eq!(
            uses(exclusive),
            [format!("routes/console.php:6 {exclusive} Typed")]
        );
        assert_eq!(
            uses(&format!("property {REPORT}::isolated")),
            Vec::<String>::new()
        );
    }

    #[test]
    fn a_property_laravel_never_reads_is_used_only_where_the_code_reads_it() {
        let target = format!("property {REPORT}::width");
        assert_eq!(
            uses(&target),
            [format!("app/Console/Commands/Report.php:27 {target} Typed")]
        );
    }

    #[test]
    fn a_protected_method_is_called_only_inside_its_hierarchy() {
        let target = format!("method {REPORT}::format");
        assert_eq!(
            uses(&target),
            [
                format!("app/Console/Commands/DetailedReport.php:11 {target} Typed"),
                format!("app/Console/Commands/Report.php:27 {target} Typed"),
            ],
        );
    }

    #[test]
    fn a_protected_trait_method_is_called_only_by_its_users_and_their_family() {
        let target = "method App\\Console\\Commands\\Formats::pad";
        assert_eq!(
            uses(target),
            [
                format!("app/Console/Commands/DetailedReport.php:11 {target} Typed"),
                format!("app/Console/Commands/Report.php:32 {target} Typed"),
            ],
        );
    }

    #[test]
    fn a_protected_constant_is_read_only_inside_its_hierarchy() {
        let target = format!("constant {REPORT}::LIMIT");
        assert_eq!(
            uses(&target),
            [format!(
                "app/Console/Commands/DetailedReport.php:11 {target} Typed"
            )],
        );
    }
}
