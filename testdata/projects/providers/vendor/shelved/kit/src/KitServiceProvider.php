<?php

namespace Shelved\Kit;

use Illuminate\Support\ServiceProvider;

class KitServiceProvider extends ServiceProvider
{
    public function register()
    {
        $this->app->singleton('kit', function () {
            return new Shelf();
        });
    }
}
