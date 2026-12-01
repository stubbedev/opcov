<?php

namespace App\Search;

final class InjectedIndexer
{
    use ResetsStrategy;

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
