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
    const FINAL_COLLECTIONS: &str = "app/Facts/FinalCollections.php";
    const PASS_THROUGHS: &str = "app/Facts/PassThroughs.php";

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
                ("called", "$clients->first() === null", None),
                ("counted", "$clients->first() === null", Some(Always::Falsy)),
                ("notEmpty", "!$files->last()", Some(Always::Falsy)),
                ("popped", "$files->isEmpty()", None),
                ("unguarded", "$files->isEmpty()", None),
                ("filtered", "!$kept->first()", None),
            ],
            "isEmpty() returning on an empty collection and isNotEmpty() guarding the rest hold across assignments and \
             pure functions; any other call may empty the collection through another reference, as pop() may, and \
             filter() returns a collection that may be empty",
        );
    }

    #[test]
    fn a_guard_on_a_final_collection_class_proves_nothing() {
        let why = "a final class cannot also be a NonEmptyCollection, so narrowing it to the intersection would make \
                   the non-empty side unreachable instead of non-empty";
        check(
            FINAL_COLLECTIONS,
            &[
                ("guarded", "$clients->isEmpty()", None),
                ("guarded", "$clients->first() === null", None),
                ("notEmpty", "$clients->isNotEmpty()", None),
            ],
            why,
        );
        let source = source(FINAL_COLLECTIONS);
        let start = within(&source, "ended", "{");
        let end = start
            .saturating_add(source.get(start..).unwrap().find("\n    }\n").unwrap())
            .saturating_add("\n    }".len());
        let end = u32::try_from(end).unwrap();
        let sites = Sites {
            ends: BTreeSet::from([end]),
            ..Sites::default()
        };
        let Outcomes::Analysed { ends, .. } = index().outcomes(FINAL_COLLECTIONS, &sites).unwrap()
        else {
            panic!("{FINAL_COLLECTIONS} is indexed");
        };
        assert_eq!(ends, Vec::new(), "{why}");
        let offset = u32::try_from(within(&source, "looped", "foreach (")).unwrap();
        let Iterations::Analysed { loops } = index()
            .iterations(FINAL_COLLECTIONS, &BTreeSet::from([offset]))
            .unwrap()
        else {
            panic!("{FINAL_COLLECTIONS} is indexed");
        };
        assert!(
            matches!(
                loops.as_slice(),
                [found] if matches!(&found.iteration, Iteration::MaybeEmpty { r#type: Some(r#type), .. } if r#type == "array<int, App\\Models\\File>")
            ),
            "{why}; the code after the guard is still reached and typed: {loops:?}"
        );
    }

    fn loops(path: &str, targets: &[&str]) -> BTreeMap<String, bool> {
        let source = source(path);
        let offsets: BTreeMap<u32, &str> = targets
            .iter()
            .map(|target| {
                let end = source.find(&format!(" as ${target})")).unwrap();
                let start = source.get(..end).unwrap().rfind("foreach (").unwrap();
                return (u32::try_from(start).unwrap(), *target);
            })
            .collect();
        let Iterations::Analysed { loops } = index()
            .iterations(path, &offsets.keys().copied().collect())
            .unwrap()
        else {
            panic!("{path} is indexed");
        };
        return loops
            .into_iter()
            .map(|found| {
                return (
                    offsets[&found.offset].to_owned(),
                    matches!(found.iteration, Iteration::NonEmpty { .. }),
                );
            })
            .collect();
    }

    fn proven(pairs: &[(&str, bool)]) -> BTreeMap<String, bool> {
        return pairs
            .iter()
            .map(|(target, proven)| return ((*target).to_owned(), *proven))
            .collect();
    }

    #[test]
    fn what_keeps_every_item_keeps_a_non_empty_collection_non_empty() {
        let pairs = [
            ("one", true),
            ("value", true),
            ("keyed", true),
            ("listed", true),
            ("grouped", true),
            ("nested", false),
            ("filtered", false),
        ];
        let names: Vec<&str> = pairs.iter().map(|(name, _)| return *name).collect();
        assert_eq!(
            loops(PASS_THROUGHS, &names),
            proven(&pairs),
            "map, values, keyBy and toArray keep every item, and groupBy by a scalar column puts each in a group; \
             a nested key may read an array and filter may drop every item"
        );
        check(
            PASS_THROUGHS,
            &[("kept", "$one === 1", Some(Always::Truthy))],
            "map keeps the type its callback returns",
        );
        let pairs = [("byTag", false), ("byLabel", true), ("byDecodedTag", false)];
        let names: Vec<&str> = pairs.iter().map(|(name, _)| return *name).collect();
        assert_eq!(
            loops(PASS_THROUGHS, &names),
            proven(&pairs),
            "groupBy puts an item whose key is an empty array in no group: an attribute cast to an array or a \
             property of an object that is not a model may be one"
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
                ("owned", "is_numeric($ownerId)", Some(Always::Truthy)),
            ],
            "files.client_id is an integer NOT NULL column, and so is owner_id whatever foreign keys the migrations add or \
             drop; folder_id is nullable, name is a string and a joined table's column is not the model's",
        );
        check(
            PLUCKED,
            &[
                ("selected", "is_numeric($asIs)", Some(Always::Truthy)),
                ("selected", "is_numeric($rawAlias)", None),
                ("selected", "is_numeric($alias)", None),
                ("selected", "is_numeric($added)", None),
                ("selected", "is_numeric($unselected)", None),
                ("selected", "is_numeric($otherTable)", None),
                ("unseenQuery", "is_numeric($fromVariable)", None),
                ("unseenQuery", "is_numeric($fromRepository)", None),
            ],
            "a column is typed only when the query provably selects the real column: a select alias, a column \
             of another table or a select that leaves the column out may hand pluck() something else, and a query \
             built out of sight may select anything",
        );
    }

    fn proven_loops(path: &str, pairs: &[(&str, bool)], why: &str) {
        let names: Vec<&str> = pairs.iter().map(|(name, _)| return *name).collect();
        assert_eq!(loops(path, &names), proven(pairs), "{why}");
    }

    #[test]
    fn issue_178_a_loop_over_the_collection_a_builder_chunk_passes_its_callback() {
        proven_loops(
            "app/Issues/ChunkVersions.php",
            &[("version", true), ("preparedVersion", false)],
            "Builder::chunk passes its callback a non-empty collection, also through a parameter declared Collection; \
             a call before the loop may empty it through another reference",
        );
    }

    #[test]
    fn issue_179_a_loop_over_an_is_empty_guarded_collection_past_unrelated_assignments() {
        proven_loops(
            "app/Issues/TagBackupSkip.php",
            &[("client", true), ("calledClient", false)],
            "assignments that run no code keep the guard; $this->option() between the guard and the loop is a call \
             that may empty the collection through another reference",
        );
    }

    #[test]
    fn issue_169_a_loop_over_chunk_of_an_is_empty_guarded_collection() {
        proven_loops(
            "app/Issues/FileExtractedText.php",
            &[("fileIdChunk", true), ("row", false)],
            "chunk() with a positive constant size of a non-empty collection yields a chunk; the rows a query \
             returns depend on the data",
        );
    }

    #[test]
    fn issue_168_a_loop_over_array_chunk_of_an_empty_guarded_array_past_a_second_guard() {
        proven_loops(
            "app/Issues/LinkedFileContentPrefetcher.php",
            &[("batch", true)],
            "an array is a value, so a second guard, a construction and assignments to other variables keep it \
             non-empty, and array_chunk of it by a positive constant is non-empty",
        );
    }

    #[test]
    fn issue_174_a_loop_over_a_trait_method_whose_default_and_override_return_non_empty() {
        proven_loops(
            "app/Issues/ChunksTargets.php",
            &[("categoryId", true)],
            "the trait default returns a one-element literal and the override returns array_keys of a map its \
             builder throws on when empty, so every implementation is typed non-empty",
        );
    }

    #[test]
    fn issue_175_a_loop_over_a_group_created_by_writing_an_entry_into_it() {
        proven_loops(
            "app/Issues/MetadataValues.php",
            &[
                ("groupedMapping", true),
                ("mappingIndex => [$mapping, $element]", false),
                ("writtenIndex => $writtenValues", false),
                ("missingValue", false),
                ("copiedValue", false),
                ("returnedValue", false),
            ],
            "a group created by writing an entry into it is non-empty; a parameter typed list may be empty, and a \
             lookup by a key the map may lack yields null whatever the type of the map's values, also through a \
             variable or a return",
        );
    }
}
