<?php

namespace App\Actions;

use App\Search\FileIndexStrategy;
use App\Search\IndexContext;
use App\Search\PooledContext;
use App\Search\QdrantIndexStrategy;

final class ReadAction
{
    public function __construct(public readonly IndexContext $context)
    {
        $this->context->setStrategy(app()->make(QdrantIndexStrategy::class));
    }

    public function handle(array $item): void
    {
        $this->context->addDocument($item);
    }
}
