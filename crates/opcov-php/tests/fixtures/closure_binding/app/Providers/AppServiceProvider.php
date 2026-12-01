<?php

namespace App\Providers;

use App\Support\CollectionMixin;
use App\Support\Scopes;
use Closure;
use Database\Factories\UserFactory;
use Illuminate\Filesystem\FilesystemAdapter;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Blade;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    protected $items = [];

    public function boot(): void
    {
        Collection::macro('evens', function () {
            return $this->getArrayableItems($this->items);
        });
        Collection::mixin(new CollectionMixin());
        Blade::directive('upper', function ($expression) {
            return $this->stripParentheses($expression);
        }, true);
        Blade::directive('plain', function ($expression) {
            return $this->items;
        });
        Cache::extend('mongo', function ($app) {
            return $this->getConfig('mongo');
        });
        Queue::addConnector('sqs', function () {
            return $this->items;
        });
        Storage::disk('s3')->buildTemporaryUrlsUsing(function ($path) {
            return $this->concatPathToUrl('', $path);
        });
    }

    public function adapter(FilesystemAdapter $disk): void
    {
        $disk->buildTemporaryUrlsUsing(function ($path) {
            return $this->concatPathToUrl('', $path);
        });
    }

    public function bound(Scopes $scopes): mixed
    {
        $fn = function () {
            return $this->items;
        };
        Closure::bind($fn, new Collection(), Collection::class)();
        (function () {
            return $this->modelName();
        })->call(new UserFactory());
        $unknown = function () {
            return $this->items;
        };

        return $unknown->bindTo($scopes->target(), $scopes->scope());
    }
}
