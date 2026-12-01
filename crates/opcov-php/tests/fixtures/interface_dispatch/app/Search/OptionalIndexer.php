<?php

namespace App\Search;

final class OptionalIndexer
{
    public function __construct(private readonly ?IndexStrategyInterface $strategy = null)
    {
    }

    public function index(array $item): array
    {
        return $this->strategy->buildDocument($item);
    }
}
