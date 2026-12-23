<?php

namespace App\Search;

final class QdrantIndexStrategy implements IndexStrategyInterface
{
    public function buildDocument(array $item): array
    {
        return $item;
    }
}
