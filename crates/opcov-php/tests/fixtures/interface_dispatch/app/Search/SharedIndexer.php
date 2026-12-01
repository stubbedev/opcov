<?php

namespace App\Search;

class SharedIndexer
{
    protected IndexStrategyInterface $strategy;

    public function __construct(IndexStrategyInterface $strategy)
    {
        $this->strategy = $strategy;
    }

    public function index(array $item): array
    {
        return $this->strategy->buildDocument($item);
    }
}
