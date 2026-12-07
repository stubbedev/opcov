#[cfg(test)]
mod chunk_callbacks {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Iteration, Iterations, Project, Unproven};

    const EXPORTER: &str = "app/Exports/Exporter.php";
    const QUERY: &str = "Illuminate\\Database\\Query\\Builder";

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

    fn chunked(method: &str) -> Iteration {
        return Iteration::Chunked {
            method: method.to_owned(),
        };
    }

    fn unproven(iteration: &Iteration) -> Option<&Unproven> {
        return match iteration {
            Iteration::MaybeEmpty { unproven, .. } => unproven.as_ref(),
            Iteration::NonEmpty { .. }
            | Iteration::Returned { .. }
            | Iteration::Chunked { .. }
            | Iteration::Entered { .. }
            | Iteration::Guarded { .. }
            | Iteration::MaybeSkipped => panic!("{iteration:?} is proven"),
        };
    }

    fn kept(method: &str) -> Unproven {
        return Unproven::ChunkKept {
            method: format!("{QUERY}::{method}"),
            parameter: "$rows".to_owned(),
        };
    }

    #[test]
    fn a_loop_over_the_chunk_a_builder_passes_its_callback_cannot_run_zero_times() {
        let found = iterations(&[
            "$clientRows",
            "$genericClientRows",
            "$row",
            "$untypedRow",
            "$number",
            "$keyed",
            "$named",
            "$byStatus",
            "$tried",
            "$later",
            "$passRow",
            "$related",
        ]);
        let expected: BTreeMap<String, Iteration> = [
            ("$clientRows", "App\\Exports\\InvoiceQuery::chunkById"),
            (
                "$genericClientRows",
                "App\\Exports\\GenericInvoiceQuery<App\\Exports\\Invoice>::chunkById",
            ),
            ("$row", "Illuminate\\Database\\Query\\Builder::chunk"),
            ("$untypedRow", "Illuminate\\Database\\Query\\Builder::chunk"),
            (
                "$number",
                "Illuminate\\Database\\Eloquent\\Builder<Illuminate\\Database\\Eloquent\\Model>::chunkByIdDesc",
            ),
            (
                "$keyed",
                "Illuminate\\Database\\Query\\Builder::orderedChunkById",
            ),
            ("$named", "Illuminate\\Database\\Query\\Builder::chunk"),
            ("$byStatus", "Illuminate\\Database\\Query\\Builder::chunk"),
            ("$tried", "Illuminate\\Database\\Query\\Builder::chunk"),
            ("$later", "Illuminate\\Database\\Query\\Builder::chunk"),
            ("$passRow", "Illuminate\\Database\\Query\\Builder::chunk"),
            (
                "$related",
                "Illuminate\\Database\\Eloquent\\Relations\\HasMany<App\\Exports\\Invoice, App\\Exports\\Customer>::chunkById",
            ),
        ]
        .into_iter()
        .map(|(target, method)| return (target.to_owned(), chunked(method)))
        .collect();
        assert_eq!(
            found, expected,
            "chunk, chunkById, chunkByIdDesc and orderedChunkById call the callback only after `$countResults === 0` broke out, \
             (HasMany forwards chunkById to its Eloquent builder when no macro shadows it); \
             groupBy by a column of database rows or by an Invoice attribute no cast or accessor makes an array, keyBy, map and values keep the chunk non-empty; \
             a loop in a try body, an if branch or the body of an outer loop that changes nothing still iterates the chunk"
        );
    }

    #[test]
    fn a_loop_the_chunk_does_not_reach_is_held_with_its_reason() {
        let found = iterations(&[
            "$paid",
            "$kept",
            "$afterCall",
            "$side",
            "$bySku",
            "$paged",
            "$byReference",
            "$byTags",
            "$byReceiptTags",
            "$polledRow",
            "$recovered",
        ]);
        let reasons: BTreeMap<&str, Option<&Unproven>> = found
            .iter()
            .map(|(target, iteration)| return (target.as_str(), unproven(iteration)))
            .collect();
        let expected = [
            ("$paid", kept("chunk")),
            ("$kept", kept("chunk")),
            ("$afterCall", kept("chunk")),
            ("$side", kept("chunk")),
            ("$bySku", kept("chunk")),
            (
                "$paged",
                Unproven::ChunkReceiver {
                    method: "App\\Exports\\Pager::chunk".to_owned(),
                },
            ),
            (
                "$recovered",
                Unproven::ChunkUnfollowed {
                    method: format!("{QUERY}::chunk"),
                },
            ),
            ("$polledRow", kept("chunk")),
            (
                "$byTags",
                Unproven::ChunkAttribute {
                    method: "Illuminate\\Database\\Eloquent\\Builder<Illuminate\\Database\\Eloquent\\Model>::chunk".to_owned(),
                    model: "App\\Exports\\Receipt".to_owned(),
                    key: "tags".to_owned(),
                },
            ),
            (
                "$byReceiptTags",
                Unproven::ChunkAttribute {
                    method: "App\\Exports\\ReceiptQuery::chunk".to_owned(),
                    model: "App\\Exports\\Receipt".to_owned(),
                    key: "tags".to_owned(),
                },
            ),
            (
                "$byReference",
                Unproven::ChunkParameter {
                    method: format!("{QUERY}::chunk"),
                    parameter: "$rows".to_owned(),
                },
            ),
        ];
        let expected: BTreeMap<&str, Option<&Unproven>> = expected
            .iter()
            .map(|(target, reason)| return (*target, Some(reason)))
            .collect();
        assert_eq!(
            reasons, expected,
            "filter can drop every row; a reassigned parameter or a call that may change the chunk forgets it; \
             partition does not keep it per side; a `*` or dotted key may give an item no group; \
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
        assert_eq!(
            unproven(&found["$accountRows"]),
            Some(&Unproven::ChunkKept {
                method: format!("{QUERY}::chunk"),
                parameter: "$rows".to_owned(),
            }),
            "Entries extends the Collection the parameter declares and overrides groupBy, and a model's newCollection can hand the callback an Entries"
        );
        assert_eq!(
            found["$valued"],
            chunked(&format!("{QUERY}::chunk")),
            "Entries keeps Laravel's values"
        );
    }

    #[test]
    fn a_relation_macro_named_like_the_chunk_method_holds_the_loop() {
        let found = iterations_in(custom_index(), custom(), SWEEPER, &["$child"]);
        assert_eq!(
            unproven(&found["$child"]),
            Some(&Unproven::ChunkMacro {
                method: "Illuminate\\Database\\Eloquent\\Relations\\HasMany<App\\Ledger\\Account, App\\Ledger\\Account>::chunkById".to_owned(),
            }),
            "Relation::macro('chunkById') runs instead of the builder's chunkById"
        );
    }

    #[test]
    fn a_read_between_the_guard_and_the_loop_keeps_the_fact() {
        let found = iterations(&["$rereadGuardedRow"]);
        assert!(
            !matches!(found["$rereadGuardedRow"], Iteration::MaybeEmpty { .. }),
            "reading $rereadGuarded in a second condition writes nothing, so the guard's fact stands: {:?}",
            found["$rereadGuardedRow"]
        );
    }

    #[test]
    fn a_statement_that_neither_writes_nor_calls_keeps_a_collection_fact() {
        let found = iterations(&["$pastAnUnsetRow"]);
        assert_eq!(
            found["$pastAnUnsetRow"],
            Iteration::Guarded {
                reason: "a guard before it proves $pastAnUnset non-empty".to_owned(),
            },
            "unset($other) writes $other and calls nothing, so the fact the guard proved about $pastAnUnset stands"
        );
    }

    #[test]
    fn an_unset_of_an_array_element_keeps_a_collection_fact() {
        let found = iterations(&["$beforeArrayUnset", "$pastAnArrayUnsetRow"]);
        assert!(
            !matches!(found["$beforeArrayUnset"], Iteration::MaybeEmpty { .. }),
            "the first loop over $passes is proven non-empty: {:?}",
            found["$beforeArrayUnset"]
        );
        assert_eq!(
            found["$pastAnArrayUnsetRow"],
            Iteration::Guarded {
                reason: "a guard before it proves $passes non-empty".to_owned(),
            },
            "unset() of an array element on a plain array writes only that array and runs no code, so $passes stays non-empty"
        );
    }

    #[test]
    fn an_unset_of_an_array_access_element_still_forgets_a_collection_fact() {
        let found = iterations(&["$pastAnArrayAccessUnsetRow"]);
        assert!(
            matches!(
                found["$pastAnArrayAccessUnsetRow"],
                Iteration::MaybeEmpty { .. }
            ),
            "unset() of a Collection element runs offsetUnset, so the fact the guard proved about $kept is forgotten: {:?}",
            found["$pastAnArrayAccessUnsetRow"]
        );
    }

    #[test]
    fn a_write_a_call_or_a_by_reference_binding_still_forgets_a_collection_fact() {
        let found = iterations(&["$pastAWriteRow", "$pastACallRow", "$pastAReferenceRow"]);
        for target in ["$pastAWriteRow", "$pastACallRow", "$pastAReferenceRow"] {
            assert!(
                matches!(found[target], Iteration::MaybeEmpty { .. }),
                "{target}: a write, a call and a by-reference binding each invalidate what the guard proved: {:?}",
                found[target]
            );
        }
    }

    #[test]
    fn a_collection_guard_holds_when_no_subclass_overrides_what_it_relies_on() {
        let found = iterations(&["$heading"]);
        assert_eq!(
            found["$heading"],
            Iteration::Returned {
                methods: vec!["App\\Exports\\Exporter::headingsOf".to_owned()],
            },
            "no class here extends Collection with its own isEmpty, map, values or all"
        );
    }

    #[test]
    fn a_callback_that_is_not_passed_a_chunk_proves_nothing() {
        let found = iterations(&["$stored", "$line", "$lazyRow"]);
        for target in ["$stored", "$line", "$lazyRow"] {
            assert!(
                matches!(
                    found[target],
                    Iteration::MaybeEmpty {
                        unproven: Some(Unproven::Data),
                        ..
                    }
                ),
                "{target}: a closure passed through a variable, each's single row and lazy's rows give no chunk, so the loop explains itself as data-dependent: {:?}",
                found[target]
            );
        }
    }

    #[test]
    fn the_reasons_read_as_sentences() {
        assert_eq!(
            kept("chunk").to_string(),
            "Illuminate\\Database\\Query\\Builder::chunk passes $rows a non-empty chunk, but the loop does not iterate a value proven to keep it non-empty"
        );
        assert_eq!(
            Unproven::ChunkReceiver {
                method: "App\\Exports\\Pager::chunk".to_owned()
            }
            .to_string(),
            "App\\Exports\\Pager::chunk is not the chunk method of a Laravel query or Eloquent builder"
        );
    }
}
