#[cfg(test)]
mod stubs {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Always, Branch, Index, Iteration, Iterations, Outcomes, Project, Sites, Test};

    const CHUNK_CALLBACKS: &str = "app/Facts/ChunkCallbacks.php";
    const GUARDS: &str = "app/Facts/Guards.php";
    const CHUNKS: &str = "app/Facts/Chunks.php";
    const LAZY_CHUNKS: &str = "app/Facts/LazyChunks.php";
    const ARRAY_CHUNKS: &str = "app/Facts/ArrayChunks.php";
    const PLUCKED: &str = "app/Facts/Plucked.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/stubs");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX
            .get_or_init(|| return Index::build(&Project::open(&root()).unwrap()).unwrap());
    }

    fn source(path: &str) -> String {
        return std::fs::read_to_string(root().join(path)).unwrap();
    }

    fn within(source: &str, function: &str, context: &str) -> usize {
        let start = source.find(&format!("function {function}(")).unwrap();
        return start.saturating_add(source.get(start..).unwrap().find(context).unwrap());
    }

    fn branch(source: &str, function: &str, condition: &str) -> Branch {
        let start = u32::try_from(within(source, function, &format!("({condition})"))).unwrap();
        let start = start.saturating_add(1);
        return Branch {
            start,
            end: start.saturating_add(u32::try_from(condition.len()).unwrap()),
            test: Test::If,
        };
    }

    fn decided(path: &str, asked: &[(&str, &str)]) -> BTreeMap<String, Option<Always>> {
        let source = source(path);
        let branches: Vec<Branch> = asked
            .iter()
            .map(|(function, condition)| return branch(&source, function, condition))
            .collect();
        let sites = Sites {
            branches: branches.iter().copied().collect(),
            ..Sites::default()
        };
        let Outcomes::Analysed {
            branches: found, ..
        } = index().outcomes(path, &sites).unwrap()
        else {
            panic!("{path} is indexed");
        };
        let found: BTreeMap<Branch, Always> = found
            .into_iter()
            .map(|decided| return (decided.branch, decided.always))
            .collect();
        return asked
            .iter()
            .zip(branches)
            .map(|((function, condition), branch)| {
                return (
                    format!("{function}: {condition}"),
                    found.get(&branch).copied(),
                );
            })
            .collect();
    }

    fn expected(pairs: &[(&str, &str, Option<Always>)]) -> BTreeMap<String, Option<Always>> {
        return pairs
            .iter()
            .map(|(function, condition, always)| {
                return (format!("{function}: {condition}"), *always);
            })
            .collect();
    }

    fn asked<'a>(pairs: &[(&'a str, &'a str, Option<Always>)]) -> Vec<(&'a str, &'a str)> {
        return pairs
            .iter()
            .map(|(function, condition, _)| return (*function, *condition))
            .collect();
    }

    fn check(path: &str, pairs: &[(&str, &str, Option<Always>)], why: &str) {
        assert_eq!(decided(path, &asked(pairs)), expected(pairs), "{why}");
    }

    #[test]
    fn the_collection_a_chunk_callback_is_passed_is_never_empty() {
        check(
            CHUNK_CALLBACKS,
            &[
                ("lastOfChunkById", "!$lastFile", Some(Always::Falsy)),
                ("firstOfEloquentChunk", "!$firstFile", Some(Always::Falsy)),
                ("untypedChunk", "$files->isEmpty()", Some(Always::Falsy)),
                ("versionsChunk", "$versions->isEmpty()", Some(Always::Falsy)),
                (
                    "filteredFirst",
                    "!$files->first(fn (File $file): bool => $file->exists)",
                    None,
                ),
            ],
            "chunk and chunkById never call back with an empty chunk, so first() and last() of it are a model, \
             also through a parameter declared as the Eloquent collection; first() with a filter may still find nothing",
        );
    }

    #[test]
    fn an_is_empty_guard_proves_the_collection_non_empty_until_something_may_empty_it() {
        check(
            GUARDS,
            &[
                ("handle", "$clients->first() === null", Some(Always::Falsy)),
                ("notEmpty", "!$files->last()", Some(Always::Falsy)),
                ("popped", "$files->isEmpty()", None),
                ("unguarded", "$files->isEmpty()", None),
                ("filtered", "!$kept->first()", None),
            ],
            "isEmpty() returning on an empty collection and isNotEmpty() guarding the rest hold across unrelated statements; \
             pop() may empty it again, and filter() returns a collection that may be empty",
        );
    }

    #[test]
    fn a_chunk_of_a_non_empty_collection_has_non_empty_chunks() {
        check(
            CHUNKS,
            &[
                ("chunked", "$chunks->isEmpty()", Some(Always::Falsy)),
                ("chunked", "!$chunk->first()", Some(Always::Falsy)),
                ("sizedByZero", "$chunks->isEmpty()", None),
            ],
            "chunk() with a positive size of a non-empty collection yields at least one chunk, each non-empty; a size of zero proves nothing",
        );
    }

    #[test]
    fn the_keys_of_a_lazy_chunk_are_never_empty() {
        check(
            LAZY_CHUNKS,
            &[("batches", "$keys === []", Some(Always::Falsy))],
            "LazyCollection::chunk() only yields chunks holding an item, so all() and array_keys() of one are non-empty",
        );
        let source = source(LAZY_CHUNKS);
        let offset = u32::try_from(within(&source, "batches", "foreach ($keys as $key)")).unwrap();
        let Iterations::Analysed { loops } = index()
            .iterations(LAZY_CHUNKS, &BTreeSet::from([offset]))
            .unwrap()
        else {
            panic!("{LAZY_CHUNKS} is indexed");
        };
        assert!(
            matches!(loops.as_slice(), [found] if matches!(found.iteration, Iteration::NonEmpty { .. })),
            "a loop over the keys of a lazy chunk is typed non-empty: {loops:?}"
        );
    }

    #[test]
    fn array_chunk_of_a_non_empty_array_with_a_positive_length_is_non_empty() {
        check(
            ARRAY_CHUNKS,
            &[
                ("chunked", "$chunks === []", Some(Always::Falsy)),
                ("chunked", "$sized === []", None),
            ],
            "array_chunk of a non-empty list by a positive literal length has a chunk; an unknown length may be zero",
        );
    }

    #[test]
    fn a_column_plucked_from_an_integer_not_null_column_is_an_integer() {
        check(
            PLUCKED,
            &[
                (
                    "clientIdsWithEligibleFiles",
                    "is_numeric($clientId)",
                    Some(Always::Truthy),
                ),
                ("clientIdsWithEligibleFiles", "is_numeric($folderId)", None),
                ("clientIdsWithEligibleFiles", "is_numeric($name)", None),
                ("clientIdsWithEligibleFiles", "is_numeric($joined)", None),
            ],
            "files.client_id is an integer NOT NULL column; folder_id is nullable, name is a string and a joined table's column is not the model's",
        );
    }
}
