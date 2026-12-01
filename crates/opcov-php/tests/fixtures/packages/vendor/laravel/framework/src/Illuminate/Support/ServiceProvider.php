<?php

namespace Illuminate\Support;

abstract class ServiceProvider
{
    protected $app;

    public function register()
    {
    }

    protected function loadRoutesFrom($path)
    {
        require $path;
    }

    protected function loadViewsFrom($path, $namespace)
    {
    }

    protected function loadMigrationsFrom($paths)
    {
    }
}
