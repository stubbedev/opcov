<?php

namespace App\Jobs;

use App\Search\ElasticContext;
use App\Search\QdrantIndexStrategy;

final class InheritedJob
{
    public function handle(ElasticContext $context, array $item): void
    {
        $context->setStrategy(new QdrantIndexStrategy());
        $context->addDocument($item);
    }
}
