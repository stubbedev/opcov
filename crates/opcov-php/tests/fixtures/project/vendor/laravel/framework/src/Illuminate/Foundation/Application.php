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

    public function registerCoreContainerAliases(): void
    {
        foreach ([
            'app' => [\Illuminate\Foundation\Application::class, \Illuminate\Contracts\Container\Container::class],
            'events' => [\Illuminate\Events\Dispatcher::class, \Illuminate\Contracts\Events\Dispatcher::class],
        ] as $key => $aliases) {
            foreach ($aliases as $alias) {
                $this->alias($key, $alias);
            }
        }
    }

    public function alias(string $abstract, string $alias): void
    {
    }
}
