<?php

namespace Illuminate\Foundation\Configuration;

use Closure;
use Illuminate\Foundation\Application;

class ApplicationBuilder
{
    public function __construct(protected Application $app)
    {
    }

    public function withProviders(array $providers = [], bool $withBootstrapProviders = true)
    {
        return $this;
    }

    public function withRouting(?Closure $using = null,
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

    public function withMiddleware(?callable $callback = null)
    {
        return $this;
    }

    public function withExceptions(?callable $using = null)
    {
        return $this;
    }

    public function create()
    {
        return $this->app;
    }
}
