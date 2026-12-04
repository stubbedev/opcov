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

    fn loop_at(path: &str, marker: &str) -> Iteration {
        return loop_at_after(path, marker, 0);
    }

    fn loop_at_after(path: &str, marker: &str, after: usize) -> Iteration {
        let source = std::fs::read_to_string(root().join(path)).unwrap();
        let start = after
            .checked_add(source.get(after..).unwrap().find(marker).unwrap())
            .unwrap();
        let offset = u32::try_from(start).unwrap();
        let Iterations::Analysed { loops } =
            index().iterations(path, &BTreeSet::from([offset])).unwrap()
        else {
            panic!("{path} is indexed");
        };
        return loops
            .into_iter()
            .find(|typed| return typed.offset == offset)
            .map(|typed| return typed.iteration)
            .unwrap();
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
    fn a_guard_that_keeps_the_bound_positive_proves_a_for_loop_entered() {
        let found = loop_at(EXPORTER, "for ($step = 0; $step < $toCreate; $step++)");
        assert!(
            matches!(found, Iteration::Guarded { .. }),
            "the guard proves $current < $minCount, so $toCreate is at least 1 and the loop is entered: {found:?}"
        );
    }

    #[test]
    fn a_bound_no_guard_keeps_positive_still_counts() {
        let source = std::fs::read_to_string(root().join(EXPORTER)).unwrap();
        let guarded = source.find("guardedBound").unwrap();
        let loose = source.find("looseBound").unwrap();
        assert!(guarded < loose);
        let found = loop_at_after(
            EXPORTER,
            "for ($step = 0; $step < $toCreate; $step++)",
            loose,
        );
        assert!(
            matches!(found, Iteration::MaybeSkipped),
            "without the guard $toCreate may be zero or negative, so the loop is held: {found:?}"
        );
    }

    #[test]
    fn a_loop_over_a_variable_assigned_from_a_proven_method_is_non_empty() {
        let found = iterations(EXPORTER, &["$pass"]);
        assert_eq!(
            found["$pass"],
            returned(&["App\\Sheets\\Exporter::templateFolderPasses"]),
            "the only return is an array literal of three elements, so the assignment keeps the loop non-empty"
        );
    }

    #[test]
    fn a_second_loop_over_the_same_variable_is_still_non_empty() {
        let found = iterations(EXPORTER, &["$copiedPass", "$thumbnailedPass"]);
        let expected = returned(&["App\\Sheets\\Exporter::templateFolderPasses"]);
        assert_eq!(
            found["$copiedPass"], expected,
            "the assignment from the call keeps the first loop non-empty: {:?}",
            found["$copiedPass"]
        );
        assert_eq!(
            found["$thumbnailedPass"], expected,
            "looping over $passes, writing $copied and unsetting it between the loops read $passes without writing it: {:?}",
            found["$thumbnailedPass"]
        );
    }

    #[test]
    fn a_write_between_the_loops_still_forgets_the_non_empty_fact() {
        let found = iterations(EXPORTER, &["$writtenPass", "$afterWrite"]);
        assert_eq!(
            found["$writtenPass"],
            returned(&["App\\Sheets\\Exporter::templateFolderPasses"]),
            "the first loop sees the non-empty return"
        );
        assert!(
            matches!(found["$afterWrite"], Iteration::MaybeEmpty { .. }),
            "$this->forget($passes) writes $passes through a by-reference argument, so the second loop may run zero times: {:?}",
            found["$afterWrite"]
        );
    }

    #[test]
    fn a_loop_over_a_parameter_every_call_proves_non_empty_is_not_held() {
        let found = iterations(EXPORTER, &["$target"]);
        assert_eq!(
            found["$target"],
            Iteration::Guarded {
                reason: "every call passes $targets non-empty".to_owned()
            },
            "the only call to buildTargets passes $targets after `empty($targets)` continued"
        );
    }

    #[test]
    fn a_loop_over_a_parameter_one_call_leaves_unproven_still_counts() {
        let found = iterations(EXPORTER, &["$rawTarget"]);
        assert!(
            matches!(found["$rawTarget"], Iteration::MaybeEmpty { .. }),
            "unguarded() passes a bare parameter, so the loop may run zero times: {:?}",
            found["$rawTarget"]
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
