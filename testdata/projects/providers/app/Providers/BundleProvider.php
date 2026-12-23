<?php

namespace App\Providers;

use Illuminate\Support\AggregateServiceProvider;

class BundleProvider extends AggregateServiceProvider
{
    protected $providers = [
        BundledProvider::class,
    ];
}
