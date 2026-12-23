<?php

namespace App\Providers;

use App\Search\IndexStrategyInterface;
use App\Search\QdrantIndexStrategy;
use Illuminate\Support\ServiceProvider;

class SearchServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->bind(IndexStrategyInterface::class, QdrantIndexStrategy::class);
    }
}
