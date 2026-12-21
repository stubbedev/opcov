#[cfg(test)]
mod chunk_callbacks {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Iteration, Iterations, Project};

    const EXPORTER: &str = "app/Exports/Exporter.php";

    const SWEEPER: &str = "app/Ledger/Sweeper.php";

    fn fixture(name: &str) -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("tests/fixtures")
            .join(name);
    }

    fn root() -> &'static Path {
        static ROOT: OnceLock<PathBuf> = OnceLock::new();
        return ROOT.get_or_init(|| return fixture("chunk_callbacks"));
    }

    fn custom() -> &'static Path {
        static ROOT: OnceLock<PathBuf> = OnceLock::new();
        return ROOT.get_or_init(|| return fixture("chunk_callbacks_custom"));
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| return Index::build(&Project::open(root()).unwrap()).unwrap());
    }

    fn custom_index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX
            .get_or_init(|| return Index::build(&Project::open(custom()).unwrap()).unwrap());
    }

    fn offset(source: &str, target: &str) -> u32 {
        let end = source.find(&format!(" as {target})")).unwrap();
        let start = source.get(..end).unwrap().rfind("foreach (").unwrap();
        return u32::try_from(start).unwrap();
    }

    fn iterations(targets: &[&str]) -> BTreeMap<String, Iteration> {
        return iterations_in(index(), root(), EXPORTER, targets);
    }

    fn iterations_in(
        index: &Index,
        root: &Path,
        path: &str,
        targets: &[&str],
    ) -> BTreeMap<String, Iteration> {
        let source = std::fs::read_to_string(root.join(path)).unwrap();
        let offsets: BTreeSet<u32> = targets
            .iter()
            .map(|target| return offset(&source, target))
            .collect();
        let Iterations::Analysed { loops } = index.iterations(path, &offsets).unwrap() else {
            panic!("{path} is indexed");
        };
        let typed: BTreeMap<u32, Iteration> = loops
            .into_iter()
            .map(|typed| return (typed.offset, typed.iteration))
            .collect();
        return targets
            .iter()
            .map(|target| {
                return (
                    (*target).to_owned(),
                    typed[&offset(&source, target)].clone(),
                );
            })
            .collect();
    }

    fn proven(found: &BTreeMap<String, Iteration>) -> BTreeMap<&str, bool> {
        return found
            .iter()
            .map(|(target, iteration)| {
                return (
                    target.as_str(),
                    matches!(iteration, Iteration::NonEmpty { .. }),
                );
            })
            .collect();
    }

    fn all(targets: &[&'static str], proven: bool) -> BTreeMap<&'static str, bool> {
        return targets
            .iter()
            .map(|target| return (*target, proven))
            .collect();
    }

    #[test]
    fn a_loop_over_the_chunk_a_builder_passes_its_callback_cannot_run_zero_times() {
        let targets = [
            "$clientRows",
            "$genericClientRows",
            "$row",
            "$untypedRow",
            "$number",
            "$keyed",
            "$named",
            "$tried",
            "$later",
            "$passRow",
            "$related",
            "$resumedRow",
        ];
        assert_eq!(
            proven(&iterations(&targets)),
            all(&targets, true),
            "chunk, chunkById, chunkByIdDesc and orderedChunkById call the callback only after `$countResults === 0` broke out, \
             (HasMany forwards chunkById to its Eloquent builder when no macro shadows it); \
             a static closure capturing by reference and given the id column and alias still gets the chunk; \
             groupBy by an Invoice attribute no cast or accessor makes an array, keyBy, map and values keep the chunk non-empty; \
             a loop in a try body, an if branch or the body of an outer loop that changes nothing still iterates the chunk"
        );
    }

    #[test]
    fn a_loop_the_chunk_does_not_reach_is_held() {
        let targets = [
            "$paid",
            "$kept",
            "$afterCall",
            "$side",
            "$bySku",
            "$byStatus",
            "$paged",
            "$byReference",
            "$byTags",
            "$byReceiptTags",
            "$polledRow",
            "$recovered",
            "$refilteredRow",
        ];
        assert_eq!(
            proven(&iterations(&targets)),
            all(&targets, false),
            "filter can drop every row, also in every pass over a closure capturing by reference; a reassigned parameter or a call that may change the chunk forgets it; \
             partition does not keep it per side; a `*` or dotted key may give an item no group, and so may a property \
             of a stdClass row, which the types cannot tell from a decoded object holding an empty array; \
             Pager::chunk is not Laravel's; a catch clause need not run; a by-reference parameter is not trusted; \
             Receipt casts tags to an array, and a Model builder's rows may be Receipts; \
             an outer loop whose condition calls a method may change the chunk before a later pass"
        );
    }

    #[test]
    fn a_collection_subclass_that_overrides_group_by_untrusts_only_group_by() {
        let found = iterations_in(
            custom_index(),
            custom(),
            SWEEPER,
            &["$accountRows", "$valued"],
        );
        assert!(
            matches!(found["$accountRows"], Iteration::MaybeEmpty { .. }),
            "Entries extends the Collection the parameter declares and overrides groupBy, and a model's newCollection can hand the callback an Entries: {:?}",
            found["$accountRows"]
        );
        assert!(
            matches!(found["$valued"], Iteration::NonEmpty { .. }),
            "Entries keeps Laravel's values: {:?}",
            found["$valued"]
        );
    }

    #[test]
    fn a_relation_macro_named_like_the_chunk_method_holds_the_loop() {
        let found = iterations_in(custom_index(), custom(), SWEEPER, &["$child"]);
        assert!(
            matches!(found["$child"], Iteration::MaybeEmpty { .. }),
            "Relation::macro('chunkById') runs instead of the builder's chunkById: {:?}",
            found["$child"]
        );
    }

    #[test]
    fn what_neither_runs_code_nor_writes_the_collection_keeps_a_guard() {
        let targets = [
            "$rereadGuardedRow",
            "$pastAnUnsetRow",
            "$beforeArrayUnset",
            "$pastAnArrayUnsetRow",
        ];
        assert_eq!(
            proven(&iterations(&targets)),
            all(&targets, true),
            "reading the collection again, unset($other) and unset() of an element of a plain array run no code and \
             write no collection, so the guard's fact stands"
        );
    }

    #[test]
    fn a_write_a_call_an_element_unset_or_a_by_reference_binding_forgets_a_guard() {
        let targets = [
            "$pastAnArrayAccessUnsetRow",
            "$pastAWriteRow",
            "$pastACallRow",
            "$pastAReferenceRow",
        ];
        assert_eq!(
            proven(&iterations(&targets)),
            all(&targets, false),
            "unset() of a Collection element runs offsetUnset; a write, a call and a by-reference binding each may \
             empty the collection the guard proved non-empty"
        );
    }

    #[test]
    fn a_collection_guard_holds_when_no_subclass_overrides_what_it_relies_on() {
        let found = iterations(&["$heading"]);
        assert!(
            matches!(found["$heading"], Iteration::NonEmpty { .. }),
            "no class here extends Collection with its own isEmpty, map, values or all, so every return of headingsOf is non-empty: {:?}",
            found["$heading"]
        );
    }

    #[test]
    fn a_callback_that_is_not_passed_a_chunk_proves_nothing() {
        let targets = ["$stored", "$line", "$lazyRow"];
        assert_eq!(
            proven(&iterations(&targets)),
            all(&targets, false),
            "a closure passed through a variable, each's single row and lazy's rows give no chunk"
        );
    }
}
