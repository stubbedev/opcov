<?php

namespace App\Providers;

use App\CleanType;
use App\Listeners\TypesListener;
use App\Services\Shelved;
use Illuminate\Events\Dispatcher;
use Illuminate\Support\Collection;
use Illuminate\Support\ServiceProvider;

class HandedServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->when(Shelved::class)->needs('$types')->give(fn () => new Collection([CleanType::ADMIN]));
        $this->app->singleton('types', fn () => new Collection([CleanType::ADMIN]));
        $this->app->extend('types', function ($types) {
            $types->each(fn ($type) => $type?->value);

            return $types?->push(CleanType::SHARED);
        });
        $this->app->resolving('types', function ($types) {
            $types?->each(fn ($type) => $type?->value);
        });
        $this->app->bind('shelved', function ($app) {
            return $app?->make(Shelved::class);
        });
    }

    public function boot(Dispatcher $events): void
    {
        $events->listen('types', [TypesListener::class, 'handle']);
        $events->listen('types', function (Collection $types): void {
            $types->each(fn ($type) => $type?->value);
        });
    }
}
