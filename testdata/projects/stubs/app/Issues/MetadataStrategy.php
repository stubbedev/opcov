<?php

namespace App\Issues;

final class MetadataStrategy
{
    use ChunksTargets;

    private function writtenCategoryIds(object $automation): array
    {
        return array_keys($this->mappingsByCategoryId($automation));
    }

    private function mappingsByCategoryId(object $automation): array
    {
        $byCategory = [];
        foreach ([1, 2] as $categoryId) {
            $byCategory[$categoryId] = 'mapping';
        }
        if ($byCategory === []) {
            throw new \RuntimeException('no mappings');
        }
        return $byCategory;
    }
}
