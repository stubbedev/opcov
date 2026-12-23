<?php

namespace App\Jobs;

use App\Search\IndexContext;
use App\Search\QdrantIndexStrategy;

final class QdrantJob
{
    public function handle(array $item): void
    {
        $context = app(IndexContext::class);
        $context->setStrategy(app(QdrantIndexStrategy::class));
        $context->getStrategy()->buildDocument($item);
        $context->describe();
        $context->addDocument($item);
    }
}
