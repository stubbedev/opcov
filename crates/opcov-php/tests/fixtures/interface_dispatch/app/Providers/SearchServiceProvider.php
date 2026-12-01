<?php

namespace App\Providers;

use App\Search\ContextualIndexer;
use App\Search\FileIndexStrategy;
use App\Search\IndexStrategyInterface;
use App\Search\PooledContext;
use App\Search\QdrantIndexStrategy;
use Illuminate\Support\ServiceProvider;

class SearchServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->bind(IndexStrategyInterface::class, QdrantIndexStrategy::class);
        $this->app->singleton(PooledContext::class);
        $this->app->when(ContextualIndexer::class)
            ->needs(IndexStrategyInterface::class)
            ->give(FileIndexStrategy::class);
    }
}
