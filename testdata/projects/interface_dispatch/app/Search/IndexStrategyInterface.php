<?php

namespace App\Search;

interface IndexStrategyInterface
{
    public function buildDocument(array $item): array;
}
