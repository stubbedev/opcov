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
}
