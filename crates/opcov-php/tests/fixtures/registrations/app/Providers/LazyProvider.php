<?php

namespace App\Providers;

use App\Events\CachesWarmed;
use App\Services\Lazy;
use Illuminate\Contracts\Support\DeferrableProvider;
use Illuminate\Support\ServiceProvider;

class LazyProvider extends ServiceProvider implements DeferrableProvider
{
    public function register(): void
    {
        $this->app->singleton(Lazy::class, fn () => new Lazy());
    }

    public function provides(): array
    {
        return [Lazy::class];
    }

    public function when(): array
    {
        return [CachesWarmed::class];
    }
}
