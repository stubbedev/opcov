<?php

namespace Illuminate\Filesystem;

use Illuminate\Support\ServiceProvider;

class FilesystemServiceProvider extends ServiceProvider
{
    public function register()
    {
        $this->app->singleton('files', function () {
            return new Filesystem();
        });

        $this->app->singleton('filesystem', function ($app) {
            return new FilesystemManager($app);
        });
    }
}
