<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;

abstract class BaseModule extends ServiceProvider
{
    public static function routesPath(): string
    {
        return static::BASE . '/late.php';
    }
}
