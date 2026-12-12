#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod deep_inputs {
    use std::fmt::Write as _;
    use std::fs;
    use std::path::Path;

    use opcov_php::{Index, Project, Request};

    use crate::fixture::fixture_copy;

    const TERMS: usize = 4000;
    const CALLS: usize = 200;
    const UNION: usize = 600;
    const NESTING: usize = 250;
    const PARENTHESES: usize = 505;

    fn write(root: &Path, path: &str, source: &str) {
        let path = root.join(path);
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(path, source).unwrap();
    }

    fn union() -> String {
        return (0..UNION)
            .map(|member| return format!("'v{member}'"))
            .collect::<Vec<_>>()
            .join("|");
    }

    fn concatenation() -> String {
        return (0..TERMS)
            .map(|term| return format!("'t{term}'"))
            .collect::<Vec<_>>()
            .join(" . ");
    }

    fn chain() -> String {
        let mut chained = String::from("(new Fluent())");
        for _ in 0..CALLS {
            chained.push_str("->next()");
        }
        return chained;
    }

    fn nested() -> String {
        let mut nested = String::new();
        for level in 0..NESTING {
            writeln!(nested, "if ($flag > {level}) {{").unwrap();
        }
        nested.push_str("(new Report())->render();\n");
        nested.push_str(&"}\n".repeat(NESTING));
        return nested;
    }

    fn parenthesised() -> String {
        return format!(
            "{}(new Report()){}",
            "(".repeat(PARENTHESES),
            ")".repeat(PARENTHESES)
        );
    }

    fn source() -> String {
        let union = union();
        return format!(
            "<?php

namespace App\\Deep;

use App\\Services\\Report;

/**
 * @method string pick({union} $choice)
 * @property {union} $choice
 */
class Fluent
{{
    public function next(): static
    {{
        return $this;
    }}

    public function report(): Report
    {{
        return new Report();
    }}
}}

class Deep
{{
    public function concatenated(): string
    {{
        $text = {concatenation};
        (new Report())->render();
        return $text;
    }}

    public function chained(): string
    {{
        return {chain}->report()->render();
    }}

    public function parenthesised(): string
    {{
        return {parenthesised}->render();
    }}

    public function nested(int $flag): void
    {{
{nested}    }}
}}
",
            concatenation = concatenation(),
            chain = chain(),
            parenthesised = parenthesised(),
            nested = nested(),
        );
    }

    #[test]
    fn deep_expressions_statements_and_docblock_unions_are_searched_without_exhausting_the_stack() {
        let root = fixture_copy("project", "deep-inputs");
        write(&root, "app/Deep/Deep.php", &source());
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(
            r#"{"targets": ["method App\\Services\\Report::render"], "within": ["app/Deep/Deep.php"]}"#,
        )
        .unwrap();
        let found: Vec<String> = index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{}", found.path, found.line))
            .collect();
        let nesting_line = 45 + NESTING;
        assert_eq!(
            found,
            [
                "app/Deep/Deep.php:29".to_owned(),
                "app/Deep/Deep.php:35".to_owned(),
                "app/Deep/Deep.php:40".to_owned(),
                format!("app/Deep/Deep.php:{nesting_line}"),
            ]
        );
    }
}
