#[cfg(test)]
mod returned_iterables {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Iteration, Iterations, Project};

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

    fn all<'t>(targets: &[&'t str], proven: bool) -> BTreeMap<&'t str, bool> {
        return targets
            .iter()
            .map(|target| return (*target, proven))
            .collect();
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
        assert_eq!(
            proven(&iterations(EXPORTER, &targets)),
            all(&targets, true),
            "a method declared only `array` is typed by its returns: literals, and values a guard on an array proved \
             non-empty, kept so by array_keys and array_map"
        );
    }

    #[test]
    fn a_loop_over_a_constant_list_a_method_returns_cannot_run_zero_times() {
        let targets = ["$choice", "$field"];
        assert_eq!(
            proven(&iterations("app/Sheets/UserTools.php", &targets)),
            all(&targets, true),
            "a method whose docblock declares a list that may be empty is typed by its returns when they fit it: \
             a literal list of enum cases, and array_keys of a non-empty class constant"
        );
    }

    #[test]
    fn a_return_that_may_be_empty_leaves_the_loop_unproven() {
        let targets = [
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
        ];
        assert_eq!(
            proven(&iterations(EXPORTER, &targets)),
            all(&targets, false),
            "filter loses non-emptiness; a call or a write between guard and return forgets it, and a by-reference \
             capture anywhere in the method leaves its returns untyped; empty() proves nothing on an object; a \
             Collection subclass overriding isEmpty is not trusted, and since LyingCollection extends Collection, no \
             guard on a Collection-typed value is trusted either; an untyped method can fall off its end; a generator \
             may yield nothing"
        );
    }

    #[test]
    fn an_overridable_method_needs_every_override_to_return_non_empty() {
        let found = iterations(COLUMNS, &["$column", "$heading"]);
        assert!(
            matches!(found["$column"], Iteration::MaybeEmpty { .. }),
            "$this can be a NarrowColumns, whose override returns []: {:?}",
            found["$column"]
        );
        assert!(
            matches!(found["$heading"], Iteration::NonEmpty { .. }),
            "Columns::headings and NarrowColumns::headings both return a literal: {:?}",
            found["$heading"]
        );
    }

    #[test]
    fn an_abstract_method_is_proven_through_every_concrete_implementation() {
        let found = iterations(REPORT, &["$section", "$undefined"]);
        assert!(
            matches!(found["$section"], Iteration::NonEmpty { .. }),
            "DailyReport::sections and WeeklyReport::sections both return a literal: {:?}",
            found["$section"]
        );
        assert!(
            matches!(found["$undefined"], Iteration::MaybeEmpty { .. }),
            "no class declares the method, so what runs is unknown: {:?}",
            found["$undefined"]
        );
    }

    #[test]
    fn a_fact_about_a_related_value_does_not_reach_the_loop() {
        let found = iterations(EXPORTER, &["$mappedGuardRow", "$target"]);
        assert!(
            matches!(found["$mappedGuardRow"], Iteration::MaybeEmpty { .. }),
            "empty($ids) where $ids = array_map(cb, $rows) narrows $ids, not $rows: {:?}",
            found["$mappedGuardRow"]
        );
        assert!(
            matches!(found["$target"], Iteration::MaybeEmpty { .. }),
            "$targets is declared list<int>; that every caller passes it non-empty is not its type: {:?}",
            found["$target"]
        );
        let found = loop_at(EXPORTER, "for ($step = 0; $step < $toCreate; $step++)");
        assert_eq!(
            found,
            Iteration::MaybeSkipped,
            "the guard relates $current to $minCount, which the type int of their difference does not carry"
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
        let targets = ["$pass", "$copiedPass", "$thumbnailedPass", "$writtenPass"];
        assert_eq!(
            proven(&iterations(EXPORTER, &targets)),
            all(&targets, true),
            "the only return of templateFolderPasses is an array literal of three elements; looping over $passes, \
             writing $copied and unsetting it between the loops read $passes without writing it"
        );
    }

    #[test]
    fn a_write_between_the_loops_still_forgets_the_non_empty_fact() {
        let found = iterations(EXPORTER, &["$afterWrite"]);
        assert!(
            matches!(found["$afterWrite"], Iteration::MaybeEmpty { .. }),
            "$this->forget($passes) writes $passes through a by-reference argument, so the second loop may run zero times: {:?}",
            found["$afterWrite"]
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
}
