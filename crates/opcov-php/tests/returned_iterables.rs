#[cfg(test)]
mod returned_iterables {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Iteration, Iterations, Project, Unproven};

    const EXPORTER: &str = "app/Sheets/Exporter.php";
    const COLUMNS: &str = "app/Sheets/Columns.php";
    const REPORT: &str = "app/Sheets/Report.php";

    fn root() -> &'static Path {
        static ROOT: OnceLock<std::path::PathBuf> = OnceLock::new();
        return ROOT.get_or_init(|| {
            return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/returned_iterables");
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

    fn iterations(path: &str, targets: &[&str]) -> BTreeMap<String, Iteration> {
        let source = std::fs::read_to_string(root().join(path)).unwrap();
        let offsets: BTreeSet<u32> = targets
            .iter()
            .map(|target| return offset(&source, target))
            .collect();
        let Iterations::Analysed { loops } = index().iterations(path, &offsets).unwrap() else {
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

    fn returned(methods: &[&str]) -> Iteration {
        return Iteration::Returned {
            methods: methods
                .iter()
                .map(|method| return (*method).to_owned())
                .collect(),
        };
    }

    fn unproven(iteration: &Iteration) -> Option<&Unproven> {
        return match iteration {
            Iteration::MaybeEmpty { unproven, .. } => unproven.as_ref(),
            _ => None,
        };
    }

    fn at(method: &str, line: u32) -> Unproven {
        return Unproven::Return {
            method: format!("App\\Sheets\\{method}"),
            line,
        };
    }

    #[test]
    fn a_loop_over_a_private_method_whose_every_return_is_non_empty_cannot_run_zero_times() {
        let targets = [
            "$emptyGuarded",
            "$countGuarded",
            "$bangGuarded",
            "$lessGuarded",
            "$identicalGuarded",
            "$ternary",
            "$matched",
        ];
        let found = iterations(EXPORTER, &targets);
        let expected: BTreeMap<String, Iteration> = [
            ("$emptyGuarded", "emptyGuarded"),
            ("$countGuarded", "countGuarded"),
            ("$bangGuarded", "bangGuarded"),
            ("$lessGuarded", "lessGuarded"),
            ("$identicalGuarded", "identicalGuarded"),
            ("$ternary", "ternary"),
            ("$matched", "matched"),
        ]
        .into_iter()
        .map(|(target, method)| {
            return (
                target.to_owned(),
                returned(&[&format!("App\\Sheets\\Exporter::{method}")]),
            );
        })
        .collect();
        assert_eq!(
            found, expected,
            "literals, and values a guard on an array proved non-empty, kept so by array_values, array_keys and array_map"
        );
    }

    #[test]
    fn a_return_that_may_be_empty_is_named_with_its_line() {
        let found = iterations(
            EXPORTER,
            &[
                "$filtered",
                "$disturbed",
                "$reassigned",
                "$emptyOnObject",
                "$lying",
                "$aliasedGuard",
                "$fallsThrough",
                "$generated",
                "[$sheet, $title]",
                "$notEmptyBranch",
                "$countedElse",
            ],
        );
        let reasons: BTreeMap<&str, Option<&Unproven>> = found
            .iter()
            .map(|(target, iteration)| return (target.as_str(), unproven(iteration)))
            .collect();
        let expected = [
            ("$filtered", at("Exporter::filtered", 101)),
            ("$disturbed", at("Exporter::disturbed", 110)),
            ("$reassigned", at("Exporter::reassigned", 119)),
            ("$emptyOnObject", at("Exporter::emptyOnObject", 127)),
            ("$lying", at("Exporter::lying", 135)),
            ("$aliasedGuard", at("Exporter::aliasedGuard", 147)),
            ("[$sheet, $title]", at("Exporter::sheetsFor", 22)),
            ("$notEmptyBranch", at("Exporter::notEmptyBranch", 68)),
            ("$countedElse", at("Exporter::countedElse", 80)),
            (
                "$fallsThrough",
                Unproven::FallsThrough {
                    method: "App\\Sheets\\Exporter::fallsThrough".to_owned(),
                },
            ),
            (
                "$generated",
                Unproven::Generator {
                    method: "App\\Sheets\\Exporter::generated".to_owned(),
                },
            ),
        ];
        let expected: BTreeMap<&str, Option<&Unproven>> = expected
            .iter()
            .map(|(target, reason)| return (*target, Some(reason)))
            .collect();
        assert_eq!(
            reasons, expected,
            "filter loses non-emptiness; a call, a write or a by-reference capture between guard and return forgets it; empty() proves nothing on an object; \
             a Collection subclass overriding isEmpty is not trusted, and since LyingCollection extends Collection, \
             no guard on a Collection-typed value is trusted either; an untyped method can fall off its end; a generator may yield nothing"
        );
    }

    #[test]
    fn an_overridable_method_needs_every_override_to_return_non_empty() {
        let found = iterations(COLUMNS, &["$column", "$heading"]);
        assert_eq!(
            unproven(&found["$column"]),
            Some(&at("NarrowColumns::columns", 9)),
            "$this can be a NarrowColumns, whose override returns []"
        );
        assert_eq!(
            found["$heading"],
            returned(&[
                "App\\Sheets\\Columns::headings",
                "App\\Sheets\\NarrowColumns::headings"
            ])
        );
    }

    #[test]
    fn an_abstract_method_is_proven_through_every_concrete_implementation() {
        let found = iterations(REPORT, &["$section", "$undefined"]);
        assert_eq!(
            found["$section"],
            returned(&[
                "App\\Sheets\\DailyReport::sections",
                "App\\Sheets\\WeeklyReport::sections"
            ])
        );
        assert_eq!(
            unproven(&found["$undefined"]),
            Some(&Unproven::Dispatch {
                method: "App\\Sheets\\Report::undefined".to_owned()
            }),
            "no class declares the method, so what runs is unknown"
        );
    }

    #[test]
    fn a_guard_on_an_array_mapped_from_the_iterable_proves_the_loop_non_empty() {
        let found = iterations(EXPORTER, &["$mappedGuardRow"]);
        assert!(
            !matches!(found["$mappedGuardRow"], Iteration::MaybeEmpty { .. }),
            "empty($ids) where $ids = array_map(cb, $rows) proves $rows non-empty, since array_map keeps the count: {:?}",
            found["$mappedGuardRow"]
        );
    }

    #[test]
    fn the_reason_reads_as_a_sentence() {
        assert_eq!(
            at("Exporter::filtered", 101).to_string(),
            "the return on line 101 of App\\Sheets\\Exporter::filtered may be empty"
        );
    }
}
