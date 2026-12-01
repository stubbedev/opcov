#[cfg(test)]
mod inferred_receivers {
    use std::fs;
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    const USER_RENAME: &str = "method App\\Models\\User::rename";
    const ADMIN_RENAME: &str = "method App\\Models\\Admin::rename";
    const TASK_OWNER: &str = "method App\\Models\\Task::owner";
    const OWNER_ACCOUNT: &str = "method App\\Models\\Owner::account";
    const MODEL_UPDATE: &str = "method Illuminate\\Database\\Eloquent\\Model::update";
    const AUTHENTICATED: &str = "app/Uses/Authenticated.php";

    fn fixture() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/inferred_receivers");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX
            .get_or_init(|| return Index::build(&Project::open(&fixture()).unwrap()).unwrap());
    }

    fn copy(from: &Path, to: &Path) {
        fs::create_dir_all(to).unwrap();
        for entry in fs::read_dir(from).unwrap() {
            let entry = entry.unwrap();
            let target = to.join(entry.file_name());
            if entry.file_type().unwrap().is_dir() {
                copy(&entry.path(), &target);
            } else {
                fs::copy(entry.path(), target).unwrap();
            }
        }
    }

    fn uses_in(index: &Index, targets: &[&str], within: &str) -> Vec<String> {
        return index
            .uses(&Request {
                targets: targets
                    .iter()
                    .map(|target| return target.parse().unwrap())
                    .collect(),
                within: vec![within.to_owned()],
            })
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

    fn at(path: &str, lines: &[(u32, &str, &str)]) -> Vec<String> {
        return lines
            .iter()
            .map(|(line, target, resolution)| return format!("{path}:{line} {target} {resolution}"))
            .collect();
    }

    #[test]
    fn the_authenticated_user_is_the_model_of_the_guards_eloquent_provider() {
        assert_eq!(
            uses_in(index(), &[USER_RENAME, ADMIN_RENAME], AUTHENTICATED),
            at(
                AUTHENTICATED,
                &[
                    (12, ADMIN_RENAME, "Typed"),
                    (12, USER_RENAME, "Typed"),
                    (17, ADMIN_RENAME, "Typed"),
                    (17, USER_RENAME, "Typed"),
                    (22, ADMIN_RENAME, "Typed"),
                    (22, USER_RENAME, "Typed"),
                    (23, ADMIN_RENAME, "Typed"),
                    (28, ADMIN_RENAME, "Typed"),
                    (29, ADMIN_RENAME, "Typed"),
                    (29, USER_RENAME, "Typed"),
                    (30, USER_RENAME, "Typed"),
                    (31, USER_RENAME, "Typed"),
                    (36, ADMIN_RENAME, "Typed"),
                    (36, USER_RENAME, "Typed"),
                ]
            ),
            "a named guard is its provider's model (api falls back to defaults.provider); \
             the default guard, Auth::user(), auth()->user(), $request->user() and an untyped \
             guard() helper may be any guard, since the auth middleware switches the default \
             with shouldUse"
        );
    }

    #[test]
    fn a_guard_with_a_driver_laravel_does_not_build_leaves_the_default_user_untyped() {
        let root = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!(
            "inferred-receivers-custom-guard-{}",
            std::process::id()
        ));
        if root.exists() {
            fs::remove_dir_all(&root).unwrap();
        }
        copy(&fixture(), &root);
        let config = fs::read_to_string(root.join("config/auth.php")).unwrap();
        fs::write(
            root.join("config/auth.php"),
            config.replace(
                "'driver' => 'token',",
                "'driver' => 'passport',\n            'provider' => 'users',",
            ),
        )
        .unwrap();
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let found = uses_in(&index, &[USER_RENAME, ADMIN_RENAME], AUTHENTICATED);
        fs::remove_dir_all(&root).unwrap();
        assert_eq!(
            found
                .iter()
                .filter(|found| return found.ends_with(" Typed"))
                .cloned()
                .collect::<Vec<_>>(),
            at(
                AUTHENTICATED,
                &[
                    (23, ADMIN_RENAME, "Typed"),
                    (28, ADMIN_RENAME, "Typed"),
                    (30, USER_RENAME, "Typed")
                ]
            ),
            "a guard whose driver only a custom creator builds may return any user, so only the \
             named session guards stay typed: {found:?}"
        );
    }

    #[test]
    fn a_method_without_a_return_type_returns_what_its_bodies_return() {
        assert_eq!(
            uses_in(
                index(),
                &[TASK_OWNER, OWNER_ACCOUNT],
                "app/Uses/Returned.php"
            ),
            at(
                "app/Uses/Returned.php",
                &[
                    (12, TASK_OWNER, "Typed"),
                    (13, TASK_OWNER, "Typed"),
                    (14, TASK_OWNER, "Typed"),
                    (15, TASK_OWNER, "Typed"),
                    (16, TASK_OWNER, "Unresolved(Receiver)"),
                    (17, TASK_OWNER, "Typed"),
                    (18, OWNER_ACCOUNT, "Typed"),
                    (19, TASK_OWNER, "Typed"),
                    (20, TASK_OWNER, "Typed"),
                    (21, OWNER_ACCOUNT, "Typed"),
                ]
            ),
            "first() returns the builder's model, new Task a Task, a call of another inferred \
             method its type, a mixed parameter stays unknown, an overridable method returns \
             what any override returns, and a declared Builder without type arguments takes the \
             model of the builder its bodies return"
        );
    }

    #[test]
    fn a_model_event_closure_registered_on_a_named_class_receives_that_model() {
        assert_eq!(
            uses_in(index(), &[TASK_OWNER, OWNER_ACCOUNT], "app/Providers"),
            [
                format!("app/Providers/EventProvider.php:14 {TASK_OWNER} Typed"),
                format!("app/Providers/EventProvider.php:16 {OWNER_ACCOUNT} Typed"),
                format!("app/Providers/EventProvider.php:18 {TASK_OWNER} Unresolved(Receiver)"),
            ],
            "Task::created and Owner::saving outside the model pass that model; a static created \
             of a class that is no model passes nothing opcov knows"
        );
    }

    #[test]
    fn a_model_event_closure_receives_the_model() {
        assert_eq!(
            uses_in(index(), &[TASK_OWNER, MODEL_UPDATE], "app/Models"),
            [
                format!(
                    "app/Models/Concerns/Tracked.php:10 {MODEL_UPDATE} via App\\Models\\Task Typed"
                ),
                format!("app/Models/Task.php:15 {TASK_OWNER} Typed"),
                format!("app/Models/Task.php:17 {TASK_OWNER} Typed"),
                format!("app/Models/Task.php:19 {TASK_OWNER} Unresolved(Receiver)"),
            ],
            "static::created and static::saving pass the model to a closure and an arrow function, \
             in the model and in a trait's boot method for each model using it; withoutEvents \
             passes nothing"
        );
    }
}
