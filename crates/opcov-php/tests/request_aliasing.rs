#[cfg(test)]
mod request_aliasing {
    use std::path::Path;

    use opcov_php::{Index, Project, Request};

    const ALIASES: &str = "tests/Feature/AliasTest.php";
    const SHOW: &str = "method App\\Http\\Controllers\\ProfileController::show";
    const SETTINGS: &str = "method App\\Http\\Controllers\\ProfileController::settings";

    fn uses(targets: &[&str]) -> Vec<String> {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/request_aliasing");
        let project = Project::open(&root).unwrap().with_development();
        let index = Index::build(&project).unwrap();
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec![ALIASES.to_owned()],
        };
        return index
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

    #[test]
    fn a_url_swapped_between_variables_keeps_one_route_however_often_it_is_swapped() {
        assert_eq!(
            uses(&[SHOW, SETTINGS]),
            vec![
                format!("{ALIASES}:108 {SHOW} Typed"),
                format!("{ALIASES}:115 {SETTINGS} ByName"),
                format!("{ALIASES}:115 {SHOW} ByName"),
            ]
        );
    }
}
