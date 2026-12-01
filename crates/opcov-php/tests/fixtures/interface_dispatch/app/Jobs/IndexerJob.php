<?php

namespace App\Jobs;

use App\Search\ContextualIndexer;
use App\Search\ExplicitIndexer;
use App\Search\FileIndexStrategy;
use App\Search\InjectedIndexer;

final class IndexerJob
{
    public function injected(InjectedIndexer $indexer, array $item): void
    {
        $indexer->index($item);
    }

    public function contextual(ContextualIndexer $indexer, array $item): void
    {
        $indexer->index($item);
    }

    public function explicit(array $item): void
    {
        (new ExplicitIndexer(new FileIndexStrategy()))->index($item);
    }
}
