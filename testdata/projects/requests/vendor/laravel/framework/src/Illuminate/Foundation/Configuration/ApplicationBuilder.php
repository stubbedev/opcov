<?php

namespace Illuminate\Foundation\Configuration;

use Closure;
use Illuminate\Foundation\Application;

class ApplicationBuilder
{
    public function __construct(protected Application $app)
    {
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

    public function create()
    {
        return $this->app;
    }
}
