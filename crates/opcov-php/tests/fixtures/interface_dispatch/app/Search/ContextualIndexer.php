<?php

namespace App\Search;

final class ContextualIndexer
{
    private IndexStrategyInterface $strategy;

    public function __construct(IndexStrategyInterface $strategy)
    {
        $this->strategy = $strategy;
    }

    public function index(array $item): array
    {
        return $this->strategy->buildDocument($item);
    }
}
