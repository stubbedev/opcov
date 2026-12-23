<?php

namespace Illuminate\Foundation\Configuration;

use Illuminate\Foundation\Application;

class ApplicationBuilder
{
    public function __construct(protected Application $app)
    {
    }

    public function withEvents(iterable|bool $discover = true): static
    {
        return $this;
    }

    public function withRouting(?string $web = null): static
    {
        return $this;
    }

    public function create(): Application
    {
        return $this->app;
    }
}
