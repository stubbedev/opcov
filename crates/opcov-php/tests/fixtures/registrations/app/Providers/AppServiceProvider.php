<?php

namespace App\Providers;

use App\Support\StrMixin;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Query\Builder as QueryBuilder;
use Illuminate\Http\Request as HttpRequest;
use Illuminate\Support\Carbon;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Request;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\ServiceProvider;
use Illuminate\Support\Str;

class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('request', fn () => new HttpRequest());

        $this->app->extend('files', function ($files) {
            return $files;
        });
    }

    public function boot(): void
    {
        Str::macro('handleize', function (string $value): string {
            return Str::lower($value);
        });

        Collection::macro('evens', function () {
            return $this;
        });

        Str::mixin(new StrMixin());

        Request::macro('tenant', fn () => null);

        Builder::macro('whereActive', fn () => $this);

        QueryBuilder::macro('explainPlan', fn () => []);

        Carbon::macro('quarterName', fn () => '');

        Storage::extend('dropbox', function ($app, array $config) {
            return null;
        });

        $this->app['log']->extend('graylog', function ($app, array $config) {
            return null;
        });

        Auth::provider('ldap', function ($app, array $config) {
            return null;
        });

        Auth::viaRequest('token', function ($request) {
            return null;
        });

        $this->manager()->extend('mystery', function () {
            return null;
        });

        Cache::extend('mongo', function ($app) {
            return null;
        });

        $this->booted([$this, 'warm']);
    }

    public function warm(): void
    {
    }

    private function manager(): mixed
    {
        return null;
    }
}
