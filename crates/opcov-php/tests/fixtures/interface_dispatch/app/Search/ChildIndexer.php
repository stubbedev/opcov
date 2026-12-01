<?php

namespace App\Search;

class ChildIndexer extends BaseIndexer
{
    public function reindex(array $item): array
    {
        return $this->strategy->buildDocument($item);
    }
}
