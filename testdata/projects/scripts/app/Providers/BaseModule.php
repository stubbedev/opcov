<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;

abstract class BaseModule extends ServiceProvider
{
    public function boot(): void
    {
        $this->loadRoutesFrom(static::BASE . '/booted.php');
    }

    public function register(): void
    {
        $this->loadRoutesFrom(static::BASE . '/registered.php');
    }

    public static function routesPath(): string
    {
        return static::BASE . '/late.php';
    }
}
