<?php

namespace Illuminate\Foundation;

use Illuminate\Contracts\Container\Container;
use Illuminate\Foundation\Configuration\ApplicationBuilder;

class Application implements Container
{
    public static function configure(?string $basePath = null): ApplicationBuilder
    {
        return new ApplicationBuilder(new static());
    }

    public function make(string $abstract, array $parameters = []): mixed
    {
        return null;
    }

    public function path(string $path = ''): string
    {
        return $path;
    }
}
