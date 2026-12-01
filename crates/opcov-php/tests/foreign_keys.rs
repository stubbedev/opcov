#[cfg(test)]
mod foreign_keys {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Iteration, Iterations, KeyGap, Project, Unproven};

    const EXPORTER: &str = "app/Jobs/Exporter.php";

    fn root() -> &'static Path {
        static ROOT: OnceLock<PathBuf> = OnceLock::new();
        return ROOT.get_or_init(|| {
            return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/foreign_keys");
        });
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| return Index::build(&Project::open(root()).unwrap()).unwrap());
    }

    fn offset(source: &str, target: &str) -> u32 {
        let end = source.find(&format!(" as {target})")).unwrap();
        let start = source.get(..end).unwrap().rfind("foreach (").unwrap();
        return u32::try_from(start).unwrap();
    }

    fn iterations(targets: &[&str]) -> BTreeMap<String, Iteration> {
        let source = std::fs::read_to_string(root().join(EXPORTER)).unwrap();
        let offsets: BTreeSet<u32> = targets
            .iter()
            .map(|target| return offset(&source, target))
            .collect();
        let Iterations::Analysed { loops } = index().iterations(EXPORTER, &offsets).unwrap() else {
            panic!("{EXPORTER} is indexed");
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

    fn gap(iteration: &Iteration) -> Option<&KeyGap> {
        return match iteration {
            Iteration::MaybeEmpty {
                unproven: Some(Unproven::ChunkKeys { gap, .. }),
                ..
            } => Some(gap),
            _ => None,
        };
    }

    fn chunked(method: &str) -> Iteration {
        return Iteration::Chunked {
            method: format!("Illuminate\\Database\\Eloquent\\Builder<App\\Models\\{method}"),
        };
    }

    #[test]
    fn a_query_on_the_rows_a_not_null_foreign_key_of_the_chunk_points_at_finds_a_row() {
        let found = iterations(&[
            "$client",
            "$owner",
            "$renamedOwner",
            "$batch",
            "$region",
            "$anyTeam",
            "$category",
            "$person",
            "$provenanceFile",
        ]);
        let expected: BTreeMap<String, Iteration> = [
            ("$client", chunked("Provenance>::chunkById")),
            ("$owner", chunked("File>::chunk")),
            ("$renamedOwner", chunked("File>::chunk")),
            ("$batch", chunked("File>::chunk")),
            ("$region", chunked("Office>::chunk")),
            ("$anyTeam", chunked("File>::chunk")),
            ("$category", chunked("File>::chunk")),
            ("$person", chunked("File>::chunk")),
            ("$provenanceFile", chunked("Provenance>::chunk")),
        ]
        .into_iter()
        .map(|(target, iteration)| return (target.to_owned(), iteration))
        .collect();
        assert_eq!(
            found, expected,
            "client_id is a NOT NULL foreignId()->constrained() column, plucked from an inner-joined files row and kept by unique, all and \
             Coerce::toIntList, whose body maps every id through an int cast; a renamed column keeps its key; a raw ALTER TABLE adds one; \
             the schema dump creates offices and skips the migration it lists; withTrashed() lifts SoftDeletes; constrained() pluralises \
             category and person like Str::plural; foreign()->references()->on() constrains file_id; a later migration that inlines its own \
             helpers, loops over constant, local and keyed table lists, formats SQL with sprintf and interpolation, creates a table named by \
             config, writes on another connection and changes another column only on one path leaves those keys known"
        );
    }

    fn held() -> Vec<(&'static str, KeyGap)> {
        let files = |column: &str| {
            return (String::from("files"), column.to_owned());
        };
        return vec![
            ("$folder", {
                let (table, column) = files("folder_id");
                KeyGap::Nullable { table, column }
            }),
            ("$user", {
                let (table, column) = files("owner_id");
                KeyGap::NoForeignKey { table, column }
            }),
            (
                "$team",
                KeyGap::SoftDeletes {
                    model: "App\\Models\\Team".to_owned(),
                },
            ),
            (
                "$activeClient",
                KeyGap::Constraint {
                    method: "where".to_owned(),
                },
            ),
            (
                "$archive",
                KeyGap::GlobalScope {
                    model: "App\\Models\\Archive".to_owned(),
                },
            ),
            (
                "$halfClient",
                KeyGap::Helper {
                    function: "App\\Support\\Coerce::firstHalf".to_owned(),
                },
            ),
            ("$misread", {
                let (table, column) = files("batch_id");
                KeyGap::References {
                    table,
                    column,
                    references: "batches.id".to_owned(),
                    queried: "users.id".to_owned(),
                }
            }),
            ("$reviewer", {
                let (table, column) = files("reviewer_id");
                KeyGap::Nullable { table, column }
            }),
            ("$group", {
                let (table, column) = files("group_id");
                KeyGap::NoForeignKey { table, column }
            }),
            (
                "$legacyClient",
                KeyGap::Schema {
                    table: "legacy".to_owned(),
                    column: "client_id".to_owned(),
                    path: "database/migrations/2024_01_05_000000_create_legacy_table.php"
                        .to_owned(),
                    line: 17,
                },
            ),
            (
                "$ledgerClient",
                KeyGap::Schema {
                    table: "ledgers".to_owned(),
                    column: "client_id".to_owned(),
                    path: "database/migrations/2024_01_08_000000_archive_ledgers.php".to_owned(),
                    line: 11,
                },
            ),
            (
                "$leftClient",
                KeyGap::OuterJoin {
                    method: "leftJoin".to_owned(),
                },
            ),
            ("$fixed", KeyGap::Values),
        ];
    }

    #[test]
    fn a_query_that_may_find_nothing_names_the_first_broken_condition() {
        let held = held();
        let targets: Vec<&str> = held.iter().map(|(target, _)| return *target).collect();
        let found = iterations(&targets);
        let gaps: BTreeMap<&str, Option<&KeyGap>> = found
            .iter()
            .map(|(target, iteration)| return (target.as_str(), gap(iteration)))
            .collect();
        let expected: BTreeMap<&str, Option<&KeyGap>> = held
            .iter()
            .map(|(target, gap)| return (*target, Some(gap)))
            .collect();
        assert_eq!(
            gaps, expected,
            "nullable(), no constraint, SoftDeletes without withTrashed(), an extra where in a scope, a #[ScopedBy] global scope, a helper \
             that may drop ids, a key into another table, ->nullable()->change(), dropForeign(), a Blueprint call opcov cannot read, a \
             leftJoin in the chunk query, a migration on another connection and values not taken from the chunk"
        );
    }

    #[test]
    fn the_reason_reads_as_a_sentence() {
        let reason = Unproven::ChunkKeys {
            method: "Illuminate\\Database\\Eloquent\\Builder<App\\Models\\File>::chunk".to_owned(),
            gap: KeyGap::Nullable {
                table: "files".to_owned(),
                column: "folder_id".to_owned(),
            },
        };
        assert_eq!(
            reason.to_string(),
            "Illuminate\\Database\\Eloquent\\Builder<App\\Models\\File>::chunk passes a non-empty chunk, but opcov cannot prove the loop's query finds a row: files.folder_id is nullable"
        );
    }
}
