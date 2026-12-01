#[cfg(test)]
mod template_prefilter {
    use std::path::{Path, PathBuf};

    use opcov_php::{Index, Project, Request, Resolution, Search};

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/views");
    }

    fn search(target: &str) -> Search {
        let index = Index::build(&Project::open(&root()).unwrap()).unwrap();
        return index.uses(&Request {
            targets: vec![target.parse().unwrap()],
            within: Vec::new(),
        });
    }

    #[test]
    fn templates_that_name_nothing_of_the_target_are_not_analysed() {
        let found = search("method App\\Support\\Invoker::run");
        assert_eq!(found.uses, Vec::new(), "nothing calls the method");
        assert_eq!(
            found.analysed, 3,
            "of the 26 templates only the two whose compiled code calls a method by a dynamic name are analysed, beside the class that spells the method"
        );
    }

    #[test]
    fn a_template_is_analysed_for_the_names_its_text_mentions() {
        let found = search("method App\\Support\\Money::stamp");
        assert_eq!(
            found
                .uses
                .iter()
                .map(|found| return (found.path.as_str(), found.line, found.resolution))
                .collect::<Vec<_>>(),
            vec![("resources/views/stamped.blade.php", 1, Resolution::Typed)],
            "the custom directive compiles to the static call"
        );
    }

    #[test]
    fn a_template_is_analysed_for_the_names_it_implies() {
        let found = search("method App\\Livewire\\Counter::hydrate");
        assert!(
            found
                .uses
                .iter()
                .any(|found| return found.path == "resources/views/livewire/counter.blade.php"),
            "the wire:click implies the hydrate hook, though the template never spells it: {:?}",
            found.uses
        );
    }
}
