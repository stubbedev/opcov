<?php

namespace App\Search;

final class FileIndexStrategy implements IndexStrategyInterface
{
    public function buildDocument(array $item): array
    {
        return $item;
    }
}
