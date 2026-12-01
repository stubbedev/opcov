<?php

namespace App\Providers;

use Illuminate\Database\DatabaseManager;
use Illuminate\Queue\QueueManager;
use Illuminate\Redis\RedisManager;
use Illuminate\Support\ServiceProvider;

class DataProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('db', fn ($app) => new DatabaseManager($app));
        $this->app->singleton('redis', fn ($app) => new RedisManager($app, 'phpredis', []));
        $this->app->singleton('queue', fn ($app) => new QueueManager($app));
    }
}
