<?php

namespace App\Jobs;

use App\Search\IndexContext;
use App\Search\QdrantIndexStrategy;

final class DelegatedJob
{
    public function handle(IndexContext $context, array $item): void
    {
        $context->useStrategy(new QdrantIndexStrategy());
        $context->addDocument($item);
    }
}
