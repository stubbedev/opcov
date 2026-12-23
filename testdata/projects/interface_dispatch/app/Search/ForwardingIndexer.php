<?php

namespace App\Search;

class ForwardingIndexer extends BaseIndexer
{
    public function __construct(IndexStrategyInterface $strategy, int $limit = 1)
    {
        parent::__construct($strategy);
    }

    public function forward(array $item): array
    {
        return $this->strategy->buildDocument($item);
    }
}
