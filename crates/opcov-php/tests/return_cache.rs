#[cfg(test)]
mod return_cache {
    use std::fs;
    use std::path::{Path, PathBuf};

    use opcov_php::{Build, Index, Project, Request, ReturnTypes, ScanCache};

    const BUILD: &[u8] = b"test build";
    const TASK_OWNER: &str = "method App\\Models\\Task::owner";
    const OWNER_ACCOUNT: &str = "method App\\Models\\Owner::account";
    const USER_RENAME: &str = "method App\\Models\\User::rename";
    const ADMIN_RENAME: &str = "method App\\Models\\Admin::rename";
    const RELAYED: &str = "app/Uses/Relayed.php";
    const AUTHENTICATED: &str = "app/Uses/Authenticated.php";

    const RELAY: &str = "<?php

namespace App\\Uses;

use App\\Repositories\\TaskRepository;

class Relay
{
    public function relay(TaskRepository $tasks)
    {
        return $tasks->make();
    }
}
";

    const RELAYED_SOURCE: &str = "<?php

namespace App\\Uses;

use App\\Repositories\\TaskRepository;

class Relayed
{
    public function run(Relay $relay, TaskRepository $tasks): void
    {
        $relay->relay($tasks)->owner();
        $relay->relay($tasks)->account();
    }
}
";

    const CACHED_CONFIG: &str = "<?php

return [
    'auth' => [
        'defaults' => ['guard' => 'web', 'provider' => 'users'],
        'guards' => [
            'web' => ['driver' => 'session', 'provider' => 'users'],
            'admin' => ['driver' => 'session', 'provider' => 'admins'],
            'api' => ['driver' => 'passport', 'provider' => 'users'],
        ],
        'providers' => [
            'users' => ['driver' => 'eloquent', 'model' => 'App\\\\Models\\\\User'],
            'admins' => ['driver' => 'eloquent', 'model' => 'App\\\\Models\\\\Admin'],
        ],
    ],
];
";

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

    fn project(name: &str) -> PathBuf {
        let fixture =
            Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/inferred_receivers");
        let root = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("return-cache-{name}"));
        if root.exists() {
            fs::remove_dir_all(&root).unwrap();
        }
        copy(&fixture, &root);
        fs::write(root.join("app/Uses/Relay.php"), RELAY).unwrap();
        fs::write(root.join(RELAYED), RELAYED_SOURCE).unwrap();
        return root;
    }

    fn edit(root: &Path, relative: &str, from: &str, to: &str) {
        let path = root.join(relative);
        let source = fs::read_to_string(&path).unwrap();
        assert!(source.contains(from), "{relative} contains {from}");
        fs::write(&path, source.replacen(from, to, 1)).unwrap();
    }

    fn cached(root: &Path, previous: ScanCache) -> Build {
        return Index::build_cached(&Project::open(root).unwrap(), previous).unwrap();
    }

    fn reloaded(cache: &ScanCache) -> ScanCache {
        return ScanCache::decode(BUILD, &cache.encode().unwrap()).unwrap();
    }

    fn fresh(root: &Path) -> Index {
        return Index::build(&Project::open(root).unwrap()).unwrap();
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

    fn relayed(index: &Index) -> Vec<String> {
        return uses_in(index, &[TASK_OWNER, OWNER_ACCOUNT], RELAYED);
    }

    fn authenticated(index: &Index) -> Vec<String> {
        return uses_in(index, &[USER_RENAME, ADMIN_RENAME], AUTHENTICATED);
    }

    fn results(index: &Index) -> Vec<Vec<String>> {
        return vec![
            relayed(index),
            authenticated(index),
            uses_in(index, &[TASK_OWNER, OWNER_ACCOUNT], "app"),
        ];
    }

    #[test]
    fn a_warm_build_recalls_the_inferred_return_types_and_answers_like_a_fresh_build() {
        let root = project("warm");
        let cold = cached(&root, ScanCache::new(BUILD));
        assert_eq!(cold.returns, ReturnTypes::Inferred, "a cold build infers");
        assert!(cold.changed, "a cold build fills the cache");
        assert_eq!(
            relayed(&cold.index),
            vec![format!("{RELAYED}:11 {TASK_OWNER} Typed")],
            "the relay returns what TaskRepository::make in another file returns"
        );
        let warm = cached(&root, reloaded(&cold.cache));
        assert_eq!(
            warm.returns,
            ReturnTypes::Recalled,
            "a build of an unchanged tree recalls the inferred return types"
        );
        assert!(!warm.changed, "a warm build leaves the cache unchanged");
        assert_eq!(results(&warm.index), results(&fresh(&root)));
        assert_eq!(results(&warm.index), results(&cold.index));
    }

    #[test]
    fn editing_a_callee_in_another_file_infers_the_return_types_again() {
        let root = project("callee");
        let cold = cached(&root, ScanCache::new(BUILD));
        assert_eq!(
            cached(&root, reloaded(&cold.cache)).returns,
            ReturnTypes::Recalled
        );
        edit(
            &root,
            "app/Repositories/TaskRepository.php",
            "        return new Task();",
            "        return new \\App\\Models\\Owner();",
        );
        let warm = cached(&root, reloaded(&cold.cache));
        assert_eq!(
            warm.returns,
            ReturnTypes::Inferred,
            "an edited callee invalidates the inferred return types"
        );
        assert!(warm.changed, "the new return types are written");
        assert_eq!(
            relayed(&warm.index),
            vec![format!("{RELAYED}:12 {OWNER_ACCOUNT} Typed")],
            "the relay now returns the Owner its callee returns"
        );
        assert_eq!(results(&warm.index), results(&fresh(&root)));
        assert_eq!(
            cached(&root, reloaded(&warm.cache)).returns,
            ReturnTypes::Recalled,
            "the next build recalls the new return types"
        );
    }

    #[test]
    fn a_new_cached_config_that_no_scan_reads_infers_the_return_types_again() {
        let root = project("config-cache");
        let cold = cached(&root, ScanCache::new(BUILD));
        fs::create_dir_all(root.join("bootstrap/cache")).unwrap();
        fs::write(root.join("bootstrap/cache/config.php"), CACHED_CONFIG).unwrap();
        let warm = cached(&root, reloaded(&cold.cache));
        assert_eq!(warm.parsed, 0, "the cached config is not a scanned source");
        assert_eq!(
            warm.returns,
            ReturnTypes::Inferred,
            "a file the derivation reads invalidates the inferred return types"
        );
        assert_ne!(
            authenticated(&warm.index),
            authenticated(&cold.index),
            "the cached config changes which users the inferred guard returns"
        );
        assert_eq!(results(&warm.index), results(&fresh(&root)));
    }

    #[test]
    fn a_new_composer_lock_infers_the_return_types_again() {
        let root = project("lock");
        fs::write(root.join("composer.lock"), "{\"packages\": []}\n").unwrap();
        let cold = cached(&root, ScanCache::new(BUILD));
        let warm = cached(&root, reloaded(&cold.cache));
        assert_eq!(warm.returns, ReturnTypes::Recalled);
        fs::write(
            root.join("composer.lock"),
            "{\"packages\": [], \"content-hash\": \"1\"}\n",
        )
        .unwrap();
        let relocked = cached(&root, reloaded(&warm.cache));
        assert_eq!(
            relocked.returns,
            ReturnTypes::Inferred,
            "vendor files are trusted only while composer.lock is unchanged"
        );
        assert_eq!(results(&relocked.index), results(&fresh(&root)));
    }

    fn sources(directory: &Path, found: &mut Vec<PathBuf>) {
        for entry in fs::read_dir(directory).unwrap() {
            let path = entry.unwrap().path();
            if path.is_dir() {
                sources(&path, found);
            } else if path
                .extension()
                .is_some_and(|extension| return extension == "rs")
            {
                found.push(path);
            }
        }
    }

    #[test]
    fn only_the_project_reads_the_file_system() {
        let source = Path::new(env!("CARGO_MANIFEST_DIR")).join("src");
        let gateway = source.join("project.rs");
        let mut found = Vec::new();
        sources(&source, &mut found);
        found.sort();
        let forbidden = [
            "std::fs",
            "fs::",
            "std::env",
            "env::var",
            ".is_dir()",
            ".is_file()",
            ".exists()",
            ".try_exists()",
            ".metadata()",
            ".symlink_metadata()",
            ".read_dir()",
            ".read_link()",
            ".canonicalize()",
        ];
        let offending: Vec<String> = found
            .iter()
            .filter(|path| return **path != gateway)
            .flat_map(|path| {
                let text = fs::read_to_string(path).unwrap();
                return forbidden
                    .iter()
                    .filter(|pattern| return text.contains(*pattern))
                    .map(|pattern| return format!("{} uses {pattern}", path.display()))
                    .collect::<Vec<_>>();
            })
            .collect();
        assert_eq!(
            offending,
            Vec::<String>::new(),
            "every file system read goes through Project, which journals it for the cached \
             inferred return types"
        );
    }
}
