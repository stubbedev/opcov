<?php

namespace App\Issues;

trait ChunksTargets
{
    /**
     * @param list<int> $targetIds
     * @return list<int>
     */
    public function applicableTargetIds(object $automation, array $targetIds): array
    {
        $ids = [];
        foreach ($this->writtenCategoryIds($automation) as $categoryId) {
            $ids[] = (int) $categoryId;
        }
        return $ids;
    }

    private function writtenCategoryIds(object $automation): array
    {
        return [(int) $this->resolveElement($automation)];
    }

    private function resolveElement(object $automation): int
    {
        return 1;
    }
}
