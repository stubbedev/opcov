<?php

namespace App\Providers;

use App\Services\AliasedService;
use Illuminate\Support\ServiceProvider;

class AliasingProvider extends ServiceProvider
{
    public static $kept = 'aliased.kept';

    public static $changed = 'aliased.changed';

    private static $hidden = 'aliased.hidden';

    public function register(): void
    {
        $this->app->singleton('aliasing', function () {
            return new AliasedService();
        });
        $this->app->alias('aliasing', static::$kept);
        $this->app->alias('aliasing', static::$changed);
        $this->app->alias('aliasing', self::$hidden);
    }
}
