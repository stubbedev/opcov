#[cfg(test)]
mod contextual {
    use std::path::{Path, PathBuf};

    use opcov_php::{Index, Project, Request, Resolution};

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/contextual");
    }

    fn uses(index: &Index, target: &str) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: vec![format!("method {target}").parse().unwrap()],
            within: vec!["app/Http".to_owned()],
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return (format!("{}:{}", found.path, found.line), found.resolution))
            .collect();
    }

    fn typed(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Typed);
    }

    fn dispatched(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Dispatched);
    }

    #[test]
    fn a_builder_crossing_functions_types_its_consumers() {
        let index = Index::build(&Project::open(&root()).unwrap()).unwrap();
        assert_eq!(
            uses(&index, "App\\Services\\S3Filesystem::upload"),
            [
                typed("app/Http/ArchiveController.php:15"),
                dispatched("app/Http/DraftController.php:15"),
                typed("app/Http/PhotoController.php:15"),
            ],
            "a builder passed to a helper, also through a second helper, binds there; an unbound consumer possibly reaches every implementation"
        );
        assert_eq!(
            uses(&index, "App\\Services\\LocalFilesystem::upload"),
            [
                dispatched("app/Http/DraftController.php:15"),
                typed("app/Http/VideoController.php:15"),
            ],
            "a builder returned from a helper binds where the caller gives"
        );
        assert_eq!(
            uses(&index, "App\\Services\\FtpFilesystem::upload"),
            [
                typed("app/Http/AudioController.php:15"),
                dispatched("app/Http/DraftController.php:15"),
            ],
            "a narrowed builder kept in a variable and passed on binds in the callee"
        );
        assert_eq!(
            uses(&index, "App\\Services\\MemoryFilesystem::upload"),
            [dispatched("app/Http/DraftController.php:15")],
            "a provider the application never registers binds nothing, so its consumer possibly reaches every implementation"
        );
    }
}
