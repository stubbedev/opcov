<?php

namespace Illuminate\Foundation\Configuration;

use Illuminate\Foundation\Application;
use Illuminate\Foundation\Support\Providers\EventServiceProvider as AppEventServiceProvider;

class ApplicationBuilder
{
    protected array $pendingProviders = [];

    public function __construct(protected Application $app)
    {
    }

    /**
     * @return $this
     */
    public function withKernels()
    {
        return $this;
    }

    /**
     * @return $this
     */
    public function withEvents()
    {
        if (! isset($this->pendingProviders[AppEventServiceProvider::class])) {
            $this->app->booting(function () {
                $this->app->register(AppEventServiceProvider::class);
            });
        }

        $this->pendingProviders[AppEventServiceProvider::class] = true;

        return $this;
    }

    /**
     * @return $this
     */
    public function withRouting(?\Closure $using = null,
        array|string|null $web = null,
        array|string|null $api = null,
        ?string $commands = null,
        ?string $channels = null,
        ?string $pages = null,
        ?string $health = null,
        string $apiPrefix = 'api',
        ?callable $then = null)
    {
        return $this;
    }

    /**
     * @return $this
     */
    public function withProviders(array $providers = [], bool $withBootstrapProviders = true)
    {
        return $this;
    }

    /**
     * @return $this
     */
    public function withBindings(array $bindings)
    {
        return $this;
    }

    /**
     * @return $this
     */
    public function withExceptions(?callable $using = null)
    {
        return $this;
    }

    public function create(): Application
    {
        return $this->app;
    }
}
