<?php

namespace Acme\Toolkit;

class ToolkitServiceProvider extends ToolkitBase
{
    public function register()
    {
        $this->app->singleton('toolkit', function () {
            return new Client();
        });
        $this->app->alias('toolkit', static::$abstract);
    }
}
