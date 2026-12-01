<?php

use App\Providers\ConfiguredProvider;
use App\Providers\ExceptedProvider;
use App\Providers\ReplacedProvider;
use App\Providers\ReplacementProvider;
use Illuminate\Filesystem\FilesystemServiceProvider;
use Illuminate\Support\ServiceProvider;

return [

    'providers' => ServiceProvider::defaultProviders()->merge([
        ConfiguredProvider::class,
        ReplacedProvider::class,
        ExceptedProvider::class,
    ])->replace([
        ReplacedProvider::class => ReplacementProvider::class,
    ])->except([
        ExceptedProvider::class,
        FilesystemServiceProvider::class,
    ])->toArray(),

    'aliases' => [
        'Listed' => App\Facades\Listed::class,
    ],

];
