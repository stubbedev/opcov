<?php

namespace App\Search;

final class IndexerFactory
{
    /**
     * @param class-string<ExplicitIndexer> $class
     */
    public function declared(string $class, IndexStrategyInterface $strategy): ExplicitIndexer
    {
        return new $class($strategy);
    }

    public function inferred(IndexStrategyInterface $strategy): ExplicitIndexer
    {
        $class = $this->indexerClass();
        return new $class($strategy);
    }

    public function unknown(string $class): object
    {
        return new $class();
    }

    public function counted(string $class): object
    {
        return new $class(42);
    }

    private function indexerClass()
    {
        return ExplicitIndexer::class;
    }
}
