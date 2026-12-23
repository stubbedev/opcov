<?php

namespace Illuminate\Foundation\Configuration;

use Illuminate\Foundation\Application;

class ApplicationBuilder
{
    public function __construct(protected Application $app)
    {
    }

    /**
     * @param  array  $bindings
     * @return $this
     */
    public function withBindings(array $bindings)
    {
        return $this;
    }

    /**
     * @param  array  $singletons
     * @return $this
     */
    public function withSingletons(array $singletons)
    {
        return $this;
    }

    /**
     * @param  array  $scopedSingletons
     * @return $this
     */
    public function withScopedSingletons(array $scopedSingletons)
    {
        return $this;
    }

    public function create(): Application
    {
        return $this->app;
    }
}
