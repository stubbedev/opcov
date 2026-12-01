<?php

namespace Illuminate\Foundation;

use Illuminate\Container\Container;
use Illuminate\Foundation\Configuration\ApplicationBuilder;

class Application extends Container
{
    public function __construct($basePath = null)
    {
    }

    public static function configure(?string $basePath = null)
    {
        return new ApplicationBuilder(new static($basePath));
    }

    public function basePath($path = '')
    {
        return $path;
    }
}
