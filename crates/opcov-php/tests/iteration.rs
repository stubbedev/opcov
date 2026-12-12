#[cfg(test)]
mod iteration {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{
        Check, Comparison, Index, Iteration, IterationError, Iterations, Overlaid, Project,
    };

    const ROW: &str = "<?php

namespace App\\Loops;

final class Row
{
}
";

    const SHEETS: &str = "<?php

namespace App\\Loops;

abstract class Sheets
{
    /** @return non-empty-list<Row> */
    protected function rows(): array
    {
        return [new Row()];
    }

    /** @return list<Row> */
    protected function maybe(): array
    {
        return [];
    }
}
";

    const COUNTED: &str = "<?php

namespace App\\Loops;

trait Counted
{
    /** @return non-empty-array<string, int> */
    protected function counts(): array
    {
        return ['a' => 1];
    }
}
";

    const BUILDER: &str = "<?php

namespace App\\Loops;

final class Builder extends Sheets
{
    use Counted;

    private const int MAX_SWEEPS = 3;
    private const START = 5;
    private const string CODE_ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
    private const int CODE_HALF_LENGTH = 4;
    private const int NONE = 0;
    private const int ONE = 1;

    /**
     * @param non-empty-list<int>|non-empty-array<string, int> $union
     * @param non-empty-string $text
     * @param ?non-empty-list<int> $nullable
     */
    public function build(array $union, array $others, string $text, ?array $nullable): void
    {
        foreach ($this->rows() as $inherited) {
        }
        foreach ($this->counts() as $traited) {
        }
        $later = function (): void {
            foreach ($this->rows() as $closed) {
            }
        };
        foreach ($union as $unioned) {
        }
        foreach ($this->maybe() as $maybe) {
        }
        foreach ($others as $undocumented) {
        }
        foreach ($text as $character) {
        }
        foreach ($nullable as $nulled) {
        }
        foreach (self::listed() as $listed) {
        }
        foreach (helper() as $helped) {
        }
        foreach ($this->shaped() as $shape) {
        }
        foreach ($this->optional() as $optionalShape) {
        }
        /** @var non-empty-array<string, int> $annotated */
        $annotated = $this->load();
        foreach ($annotated as $annotation) {
        }
        /** @var non-empty-list<int> $annotatedList */
        $annotatedList = $this->load();
        foreach ($annotatedList as $annotationList) {
        }
        foreach (array_slice([1, 2], 0, -1) as $sliced) {
        }
        foreach (array_slice(self::listed(), 0, -1) as $slicedList) {
        }
        foreach (array_slice([1, 2], self::NONE, -self::ONE) as $slicedConstant) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function rewritten(array $items): void
    {
        $items = [];
        foreach ($items as $rewritten) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function aliased(array $items): void
    {
        $alias = &$items;
        $alias = [];
        foreach ($items as $aliasedItem) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function through(array $items): void
    {
        $alias = &$items;
        $items = [];
        foreach ($alias as $throughAlias) {
        }
    }

    public function chunkedGuarded(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        $chunkedGuardedChunks = array_chunk($copiedFileIds, 3);
        foreach ($chunkedGuardedChunks as $chunkedGuarded) {
        }
    }

    public function chunkedGuardedConstant(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        foreach (array_chunk($copiedFileIds, self::MAX_SWEEPS) as $chunkedGuardedConstant) {
        }
    }

    public function chunkedAssignedConstant(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        $chunkedConstantChunks = array_chunk($copiedFileIds, self::MAX_SWEEPS);
        foreach ($chunkedConstantChunks as $chunkedAssignedConstant) {
        }
    }

    public function chunkedUnguarded(array $copiedFileIds): void
    {
        $chunkedUnguardedChunks = array_chunk($copiedFileIds, 3);
        foreach ($chunkedUnguardedChunks as $chunkedUnguarded) {
        }
    }

    public function chunkedByZero(array $copiedFileIds): void
    {
        if (empty($copiedFileIds)) {
            return;
        }
        $chunkedByZeroChunks = array_chunk($copiedFileIds, 0);
        foreach ($chunkedByZeroChunks as $chunkedByZero) {
        }
    }

    /** @param non-empty-list<int> $copiedFileIds */
    public function chunked(array $copiedFileIds): void
    {
        foreach (array_chunk($copiedFileIds, 3) as $chunked) {
        }
        foreach (array_chunk($copiedFileIds, 3, true) as $chunkedKeys) {
        }
        foreach (array_chunk($copiedFileIds, 0) as $chunkedZero) {
        }
        foreach (array_chunk($copiedFileIds, self::MAX_SWEEPS) as $chunkedConstant) {
        }
        foreach (array_chunk($copiedFileIds, Builder::MAX_SWEEPS) as $chunkedNamedConstant) {
        }
        foreach (array_chunk($copiedFileIds, self::NONE) as $chunkedZeroConstant) {
        }
    }

    public function chunkedMaybeEmpty(array $maybeEmpty): void
    {
        foreach (array_chunk($maybeEmpty, 3) as $chunkedMaybeEmpty) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function shared(array $items): void
    {
        $holder = ['items' => &$items];
        $holder['items'] = [];
        foreach ($items as $sharedItem) {
        }
    }

    /** @param non-empty-list<int> $items */
    public function captured(array $items): void
    {
        (function () use (&$items): void {
            $items = [];
        })();
        foreach ($items as $capturedItem) {
        }
    }

    public function sweep(int $limit): void
    {
        for ($sweep = 1; $sweep <= self::MAX_SWEEPS; $sweep++) {
        }
        for ($down = self::MAX_SWEEPS; (0 < $down); $down--) {
        }
        for ($paired = 0, $other = 10; $paired !== self::MAX_SWEEPS; $paired++) {
        }
        for ($late = self::START; $late < self::MAX_SWEEPS; $late++) {
        }
        for ($bounded = 0; $bounded < $limit; $bounded++) {
        }
        for ($counted = 0, $limit = 3; $counted < $limit; $counted++) {
        }
        for ($reassigned = 0, $reassigned = 7; $reassigned < 3; $reassigned++) {
        }
        for ($stepped = 0, $stepped++; $stepped < 3; $stepped++) {
        }
        for ($compound = 0; $compound < 3, $compound < self::MAX_SWEEPS; $compound++) {
        }
        for ($open = 0; ; $open++) {
            break;
        }
        $half = '';
        for ($code = 0; $code < self::CODE_HALF_LENGTH; $code++) {
            $half .= self::CODE_ALPHABET[random_int(0, strlen(self::CODE_ALPHABET) - 1)];
        }
    }

    /** @param non-empty-list<int> $ids */
    public function reloop(array $ids, bool $again): void
    {
        while ($again) {
            foreach ($ids as $reloopedId) {
            }
            $ids = [];
        }
    }

    public function rebound(bool $again): void
    {
        $bound = 3;
        while ($again) {
            for ($reboundStep = 0; $reboundStep < $bound; $reboundStep++) {
            }
            $bound = 0;
        }
    }

    /** @param array<string, int> $map */
    public function mapped(array $map, array $keys): void
    {
        if ($keys === []) {
            return;
        }
        foreach (array_map(fn ($key) => $map[$key], $keys) as $mappedValue) {
        }
        $mappedValues = array_map(fn ($key) => $map[$key], $keys);
        foreach ($mappedValues as $assignedMappedValue) {
        }
        foreach ([$map['a'], $map['b']] as $literalOfLookups) {
        }
    }

    /** @phpstan-return non-empty-list<int> */
    public static function listed(): array
    {
        return [1];
    }

    private function load(): array
    {
        return ['a' => 1];
    }

    /** @return array{id: int, name?: string} */
    private function shaped(): array
    {
        return ['id' => 1];
    }

    /** @return array{id?: int} */
    private function optional(): array
    {
        return [];
    }
}

/** @return non-empty-list<int> */
function helper(): array
{
    return [1];
}
";

    const BUILDER_PATH: &str = "app/Loops/Builder.php";

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/project");
            let overlay = [
                ("app/Loops/Row.php", ROW),
                ("app/Loops/Sheets.php", SHEETS),
                ("app/Loops/Counted.php", COUNTED),
                (BUILDER_PATH, BUILDER),
            ]
            .into_iter()
            .map(|(path, source)| {
                return (
                    PathBuf::from(path),
                    Overlaid::Contents(source.as_bytes().to_vec()),
                );
            })
            .collect();
            let project = Project::open(&root).unwrap().overlaid(overlay);
            return Index::build(&project).unwrap();
        });
    }

    fn offset(target: &str) -> u32 {
        let needle = format!(" as ${target})");
        let end = BUILDER.find(&needle).unwrap();
        let start = BUILDER.get(..end).unwrap().rfind("foreach (").unwrap();
        return u32::try_from(start).unwrap();
    }

    fn for_offset(counter: &str) -> u32 {
        let start = BUILDER.find(&format!("for (${counter} = ")).unwrap();
        return u32::try_from(start).unwrap();
    }

    fn answers(targets: &[&str], locate: fn(&str) -> u32) -> BTreeMap<String, Iteration> {
        let offsets: BTreeSet<u32> = targets.iter().map(|target| return locate(target)).collect();
        let Iterations::Analysed { loops } = index().iterations(BUILDER_PATH, &offsets).unwrap()
        else {
            panic!("{BUILDER_PATH} is indexed");
        };
        let typed: BTreeMap<u32, Iteration> = loops
            .into_iter()
            .map(|typed| return (typed.offset, typed.iteration))
            .collect();
        assert_eq!(typed.len(), targets.len(), "one answer per loop");
        return targets
            .iter()
            .map(|target| return ((*target).to_owned(), typed[&locate(target)].clone()))
            .collect();
    }

    fn iterations(targets: &[&str]) -> BTreeMap<String, Iteration> {
        return answers(targets, offset);
    }

    fn non_empty(type_text: &str) -> Iteration {
        return Iteration::NonEmpty {
            r#type: type_text.to_owned(),
        };
    }

    #[test]
    fn a_foreach_over_a_type_that_cannot_be_empty_is_non_empty_wherever_the_type_is_declared() {
        let found = iterations(&[
            "inherited",
            "traited",
            "closed",
            "unioned",
            "listed",
            "helped",
            "annotation",
            "shape",
        ]);
        let expected: BTreeMap<String, Iteration> = [
            ("inherited", non_empty("non-empty-list<App\\Loops\\Row>")),
            ("traited", non_empty("non-empty-array<string, int>")),
            ("closed", non_empty("non-empty-list<App\\Loops\\Row>")),
            (
                "unioned",
                non_empty("non-empty-array<string, int>|non-empty-list<int>"),
            ),
            ("listed", non_empty("non-empty-list<int>")),
            ("helped", non_empty("non-empty-list<int>")),
            ("annotation", non_empty("non-empty-array<string, int>")),
            ("shape", non_empty("array{'id': int, 'name'?: string}")),
        ]
        .into_iter()
        .map(|(target, iteration)| return (target.to_owned(), iteration))
        .collect();
        assert_eq!(found, expected);
    }

    #[test]
    fn a_foreach_over_anything_that_may_be_empty_or_is_not_an_array_stays_unproven() {
        let found = iterations(&[
            "maybe",
            "optionalShape",
            "undocumented",
            "character",
            "nulled",
            "rewritten",
            "aliasedItem",
            "throughAlias",
            "sharedItem",
            "capturedItem",
        ]);
        for (target, iteration) in &found {
            assert!(
                matches!(iteration, Iteration::MaybeEmpty { .. }),
                "{target}: {iteration:?}"
            );
        }
    }

    #[test]
    fn a_list_built_from_lookups_that_may_miss_is_non_empty_though_its_elements_may_be_null() {
        let found = iterations(&["mappedValue", "assignedMappedValue", "literalOfLookups"]);
        let proven: BTreeMap<&str, bool> = found
            .iter()
            .map(|(target, iteration)| {
                return (
                    target.as_str(),
                    matches!(iteration, Iteration::NonEmpty { .. }),
                );
            })
            .collect();
        assert_eq!(
            proven,
            BTreeMap::from([
                ("assignedMappedValue", true),
                ("literalOfLookups", true),
                ("mappedValue", true),
            ]),
            "array_map over a non-empty array and a literal keep one element per input, null or not: {found:?}"
        );
    }

    #[test]
    fn a_foreach_over_a_variable_annotated_non_empty_list_is_non_empty() {
        let found = iterations(&["annotationList"]);
        assert_eq!(
            found["annotationList"],
            non_empty("non-empty-list<int>"),
            "a `@var non-empty-list` on the iterated variable is honoured"
        );
    }

    #[test]
    fn a_slice_of_a_literal_that_keeps_an_element_is_non_empty() {
        let found = iterations(&["sliced"]);
        assert!(
            matches!(&found["sliced"], Iteration::NonEmpty { .. }),
            "array_slice([1, 2], 0, -1) keeps the first of two known elements: {:?}",
            found["sliced"]
        );
    }

    #[test]
    fn a_slice_bounded_by_class_constants_is_proven_like_literal_bounds() {
        let found = iterations(&["slicedConstant"]);
        assert!(
            matches!(&found["slicedConstant"], Iteration::NonEmpty { .. }),
            "array_slice([1, 2], self::NONE, -self::ONE) keeps the first of two known elements: {:?}",
            found["slicedConstant"]
        );
    }

    #[test]
    fn a_slice_of_a_non_empty_list_that_may_drop_every_element_is_held() {
        let found = iterations(&["slicedList"]);
        match &found["slicedList"] {
            Iteration::MaybeEmpty { .. } => {}
            other => panic!(
                "array_slice(non-empty-list, 0, -1) may drop the only element, so the loop is held: {other:?}"
            ),
        }
    }

    #[test]
    fn a_chunk_of_a_non_empty_array_is_non_empty() {
        let found = iterations(&["chunkedGuarded"]);
        assert_eq!(
            found["chunkedGuarded"],
            Iteration::NonEmpty {
                r#type: "non-empty-list<non-empty-list<mixed>>".to_owned(),
            },
            "array_chunk of an array an empty() guard proved non-empty with a positive size is typed non-empty by opcov's array_chunk stub"
        );
    }

    #[test]
    fn a_chunk_of_an_array_that_may_be_empty_or_of_a_size_that_is_not_positive_stays_unproven() {
        let found = iterations(&["chunkedUnguarded", "chunkedByZero"]);
        for target in ["chunkedUnguarded", "chunkedByZero"] {
            assert!(
                matches!(found[target], Iteration::MaybeEmpty { .. }),
                "{target}: array_chunk may be empty unless the source is non-empty and the size is a positive literal: {:?}",
                found[target]
            );
        }
    }

    #[test]
    fn a_chunk_iterated_directly_over_a_non_empty_list_is_non_empty() {
        let found = iterations(&["chunked", "chunkedKeys"]);
        for target in ["chunked", "chunkedKeys"] {
            assert!(
                matches!(found[target], Iteration::NonEmpty { .. }),
                "{target}: array_chunk of a non-empty list with a positive literal length always has a chunk: {:?}",
                found[target]
            );
        }
    }

    #[test]
    fn a_chunk_whose_length_is_a_positive_class_constant_is_proven_like_a_literal_length() {
        let targets = [
            "chunkedConstant",
            "chunkedNamedConstant",
            "chunkedGuardedConstant",
        ];
        let found = iterations(&targets);
        for target in targets {
            assert!(
                matches!(found[target], Iteration::NonEmpty { .. }),
                "{target}: array_chunk of a non-empty source with a positive class constant length always has a chunk: {:?}",
                found[target]
            );
        }
        let found = iterations(&["chunkedAssignedConstant"]);
        assert_eq!(
            found["chunkedAssignedConstant"],
            Iteration::NonEmpty {
                r#type: "non-empty-list<non-empty-list<mixed>>".to_owned(),
            },
            "a chunk length read from a class constant types the assigned chunks non-empty like a literal"
        );
    }

    #[test]
    fn a_direct_chunk_that_may_be_empty_or_whose_length_is_not_positive_stays_unproven() {
        let targets = ["chunkedZero", "chunkedZeroConstant", "chunkedMaybeEmpty"];
        let found = iterations(&targets);
        for target in targets {
            assert!(
                matches!(found[target], Iteration::MaybeEmpty { .. }),
                "{target}: array_chunk is only proven for a positive length and a non-empty source: {:?}",
                found[target]
            );
        }
    }

    fn entered(left: i64, comparison: Comparison, right: i64) -> Iteration {
        return Iteration::Entered {
            first: Check {
                left,
                comparison,
                right,
            },
        };
    }

    #[test]
    fn a_for_loop_whose_first_check_holds_on_constant_bounds_is_entered() {
        let found = answers(&["sweep", "down", "paired", "code"], for_offset);
        let expected: BTreeMap<String, Iteration> = [
            ("sweep", entered(1, Comparison::AtMost, 3)),
            ("code", entered(0, Comparison::Less, 4)),
            ("down", entered(0, Comparison::Less, 3)),
            ("paired", entered(0, Comparison::NotIdentical, 3)),
        ]
        .into_iter()
        .map(|(target, iteration)| return (target.to_owned(), iteration))
        .collect();
        assert_eq!(found, expected);
    }

    #[test]
    fn a_for_loop_whose_first_check_fails_or_is_not_constant_may_be_skipped() {
        let found = answers(
            &[
                "late",
                "bounded",
                "counted",
                "reassigned",
                "stepped",
                "compound",
                "open",
            ],
            for_offset,
        );
        for (target, iteration) in &found {
            assert_eq!(iteration, &Iteration::MaybeSkipped, "{target}");
        }
    }

    #[test]
    fn a_loop_inside_a_loop_is_not_proven_by_a_type_the_outer_loop_overwrites() {
        let found = iterations(&["reloopedId"]);
        assert!(
            matches!(found["reloopedId"], Iteration::MaybeEmpty { .. }),
            "$ids is non-empty before the while loop but emptied at the end of its body, so a second pass may iterate []: {:?}",
            found["reloopedId"]
        );
        let found = answers(&["reboundStep"], for_offset);
        assert_eq!(
            found["reboundStep"],
            Iteration::MaybeSkipped,
            "$bound is 3 before the while loop but 0 after its first pass, so the inner for loop may be skipped"
        );
    }

    #[test]
    fn a_first_check_reads_as_its_source() {
        let first = Check {
            left: 1,
            comparison: Comparison::AtMost,
            right: 3,
        };
        assert_eq!(first.to_string(), "1 <= 3");
    }

    #[test]
    fn a_file_outside_the_index_is_reported_and_a_missing_foreach_is_an_error() {
        let offsets = BTreeSet::from([0]);
        assert_eq!(
            index().iterations("tests/Unindexed.php", &offsets).unwrap(),
            Iterations::NotIndexed
        );
        assert_eq!(
            index().iterations(BUILDER_PATH, &offsets).unwrap_err(),
            IterationError::NoLoop {
                path: BUILDER_PATH.to_owned(),
                offset: 0
            }
        );
    }
}
