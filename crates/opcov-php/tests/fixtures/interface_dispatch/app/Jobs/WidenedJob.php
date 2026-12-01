<?php

namespace App\Jobs;

use App\Search\FileIndexStrategy;
use App\Search\IndexContext;
use App\Search\IndexStrategyInterface;
use App\Search\QdrantIndexStrategy;

final class WidenedJob
{
    public function __construct(private readonly IndexContext $shared)
    {
    }

    public function reset(IndexContext $context, IndexStrategyInterface $strategy, array $item): void
    {
        $context->setStrategy(new QdrantIndexStrategy());
        $context->setStrategy($strategy);
        $context->addDocument($item);
    }

    public function swap(IndexContext $context, array $item, bool $when): void
    {
        $context->setStrategy(new QdrantIndexStrategy());
        $context->swap(new FileIndexStrategy(), $when);
        $context->addDocument($item);
    }

    public function escape(IndexContext $context, array $item): void
    {
        $context->setStrategy(new QdrantIndexStrategy());
        $this->keep($context);
        $context->addDocument($item);
    }

    public function reassign(IndexContext $context, array $item): void
    {
        $context->setStrategy(new QdrantIndexStrategy());
        $context = $this->shared;
        $context->addDocument($item);
    }

    public function loop(IndexContext $context, array $items): void
    {
        $context->setStrategy(new QdrantIndexStrategy());
        foreach ($items as $item) {
            $context->addDocument($item);
            $context->setStrategy(new FileIndexStrategy());
        }
    }

    private function keep(IndexContext $context): void
    {
    }
}
