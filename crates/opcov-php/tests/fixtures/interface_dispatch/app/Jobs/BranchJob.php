<?php

namespace App\Jobs;

use App\Search\IndexContext;
use App\Search\QdrantIndexStrategy;

final class BranchJob
{
    public function handle(IndexContext $context, array $item, bool $qdrant): void
    {
        if ($qdrant) {
            $context->setStrategy(new QdrantIndexStrategy());
        }
        $context->addDocument($item);
    }
}
