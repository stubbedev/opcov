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
}
