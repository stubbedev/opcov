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

    public function registerCoreContainerAliases()
    {
        foreach ([
            'app' => [self::class, \Illuminate\Contracts\Container\Container::class, \Illuminate\Contracts\Foundation\Application::class, \Psr\Container\ContainerInterface::class],
        ] as $key => $aliases) {
            foreach ($aliases as $alias) {
                $this->alias($key, $alias);
            }
        }
    }

    public function alias($abstract, $alias)
    {
    }
}
