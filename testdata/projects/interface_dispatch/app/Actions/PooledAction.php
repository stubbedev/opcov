<?php

namespace App\Actions;

use App\Search\FileIndexStrategy;
use App\Search\IndexContext;
use App\Search\PooledContext;
use App\Search\QdrantIndexStrategy;

final class PooledAction
{
    public function __construct(public readonly PooledContext $context)
    {
        $this->context->setStrategy(app()->make(QdrantIndexStrategy::class));
    }

    public function handle(array $item): void
    {
        $this->context->addDocument($item);
    }
}
