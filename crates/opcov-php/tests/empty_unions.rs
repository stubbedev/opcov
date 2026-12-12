#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod empty_unions {
    use std::fs;

    use opcov_php::{Index, Project, Request};

    use crate::fixture::fixture_copy;

    const SOURCE: &str = "<?php

namespace App\\Empty;

use App\\Services\\Report;

class Encoded
{
    public function encode(): string
    {
        $encoded = json_encode([]);
        $listed = json_encode([[], []]);
        (new Report())->render();
        return $encoded . $listed;
    }
}
";

    #[test]
    fn a_value_whose_elements_flatten_to_nothing_is_converted_without_a_type() {
        let root = fixture_copy("project", "empty-unions");
        let path = root.join("app/Empty/Encoded.php");
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(&path, SOURCE).unwrap();
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Services\\Report::render"], "within": ["app/Empty/Encoded.php"]}"#,
        )
        .unwrap();
        let found: Vec<String> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{}", found.path, found.line))
            .collect();
        assert_eq!(found, ["app/Empty/Encoded.php:13"]);
    }
}
