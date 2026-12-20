<?php

namespace Illuminate\Foundation;

use Illuminate\Contracts\Foundation\Application as ApplicationContract;
use Illuminate\Foundation\Configuration\ApplicationBuilder;

class Application implements ApplicationContract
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

    public function configPath($path = '')
    {
        return $path;
    }

    public function useConfigPath($path)
    {
        return $this;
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
