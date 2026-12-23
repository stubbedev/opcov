<?php

namespace App\Providers;

use Illuminate\Support\Facades\Redis;
use Illuminate\Support\ServiceProvider;

class RedisProvider extends ServiceProvider
{
    public function boot(): void
    {
        Redis::extend('phpredis', function () {
            return null;
        });
    }
}
