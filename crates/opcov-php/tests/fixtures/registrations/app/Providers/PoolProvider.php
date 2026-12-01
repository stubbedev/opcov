<?php

namespace App\Providers;

use App\Support\ChannelPool;
use Illuminate\Support\ServiceProvider;

class PoolProvider extends ServiceProvider
{
    public function boot(): void
    {
        $this->app->make(ChannelPool::class)->extend('sqs', function ($app, array $config) {
            return null;
        });
    }
}
