<?php

use App\Providers\BuiltProvider;
use Illuminate\Foundation\Application;

return Application::configure(basePath: dirname(__DIR__))
    ->withProviders([
        BuiltProvider::class,
    ])
    ->create();
