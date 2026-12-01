<?php

namespace Illuminate\Foundation;

use Illuminate\Container\Container;
use Illuminate\Contracts\Foundation\Application as ApplicationContract;
use Illuminate\Events\EventServiceProvider;
use Illuminate\Foundation\Configuration\ApplicationBuilder;
use Illuminate\Log\LogServiceProvider;

class Application extends Container implements ApplicationContract
{
    public function __construct()
    {
        $this->registerBaseServiceProviders();
        $this->registerCoreContainerAliases();
    }

    public static function configure(?string $basePath = null): ApplicationBuilder
    {
        return (new ApplicationBuilder(new static()))
            ->withKernels()
            ->withEvents()
            ->withProviders();
    }

    /**
     * @param  string|array  ...$environments
     * @return bool
     */
    public function environment(...$environments)
    {
        return false;
    }

    /**
     * @param  callable  $callback
     * @return void
     */
    public function booting($callback)
    {
    }

    /**
     * @param  \Illuminate\Support\ServiceProvider|string  $provider
     * @param  bool  $force
     * @return \Illuminate\Support\ServiceProvider
     */
    public function register($provider, $force = false)
    {
        return $provider;
    }

    protected function registerBaseServiceProviders()
    {
        $this->register(new EventServiceProvider($this));
        $this->register(new LogServiceProvider($this));
    }

    /**
     * @template TClass of object
     *
     * @param  string|class-string<TClass>  $abstract
     * @return ($abstract is class-string<TClass> ? TClass : mixed)
     */
    public function make($abstract, array $parameters = [])
    {
        return parent::make($abstract, $parameters);
    }

    public function registerCoreContainerAliases()
    {
        foreach ([
            'app' => [self::class, \Illuminate\Contracts\Container\Container::class, \Illuminate\Contracts\Foundation\Application::class, \Psr\Container\ContainerInterface::class],
            'blade.compiler' => [\Illuminate\View\Compilers\BladeCompiler::class],
        ] as $key => $aliases) {
            foreach ($aliases as $alias) {
                $this->alias($key, $alias);
            }
        }
    }
}
