<?php

namespace App\Issues;

final class MetadataValues
{
    /**
     * @param list<object{file_id: int}> $metas
     * @param list<array{0: string, 1: int}> $categoryMappings
     */
    public function convertAll(array $metas, array $categoryMappings): array
    {
        $valuesByTargetId = [];
        foreach ($metas as $meta) {
            foreach ($categoryMappings as $mappingIndex => [$mapping, $element]) {
                $values = $this->convert($element, $mapping);
                if ($values !== null) {
                    $valuesByTargetId[$meta->file_id][$mappingIndex] = $values;
                }
            }
        }
        $categoryItemIdsByTargetId = array_intersect_key([1 => 10], $valuesByTargetId);
        $written = 0;
        foreach ($categoryItemIdsByTargetId as $targetId => $categoryItemId) {
            foreach ($valuesByTargetId[$targetId] as $writtenIndex => $writtenValues) {
                $written++;
            }
        }
        return [$written];
    }

    /** @param list<array{category_id: int, mapping: string}> $elements */
    public function grouped(array $elements): int
    {
        $byCategory = [];
        foreach ($elements as $index => $element) {
            $byCategory[$element['category_id']][$index] = [$element['mapping'], $element['category_id']];
        }
        $count = 0;
        foreach ($byCategory as $categoryMappings) {
            foreach ($categoryMappings as $groupedMapping) {
                $count++;
            }
        }
        return $count;
    }

    /** @param array<int, list<int>> $map */
    public function missing(array $map, int $key): int
    {
        $count = 0;
        foreach ($map[$key] as $missingValue) {
            $count++;
        }
        return $count;
    }

    /** @param array<int, non-empty-list<int>> $map */
    public function copiedMissing(array $map, int $key): int
    {
        $count = 0;
        $copied = $map[$key];
        foreach ($copied as $copiedValue) {
            $count++;
        }
        foreach ($this->lookup($map, $key) as $returnedValue) {
            $count++;
        }
        return $count;
    }

    /** @param array<int, non-empty-list<int>> $map */
    private function lookup(array $map, int $key)
    {
        return $map[$key];
    }

    private function convert(int $element, string $mapping): ?string
    {
        return $element > 0 ? $mapping : null;
    }
}
