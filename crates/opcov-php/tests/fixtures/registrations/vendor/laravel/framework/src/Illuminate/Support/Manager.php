<?php

namespace Illuminate\Support;

use Closure;

abstract class Manager
{
    /**
     * @var \Illuminate\Contracts\Config\Repository
     */
    protected $config;

    /**
     * @var array
     */
    protected $customCreators = [];

    public function __construct(protected $container)
    {
    }

    /**
     * @return string|null
     */
    abstract public function getDefaultDriver();

    /**
     * @param  string|null  $driver
     * @return mixed
     */
    public function driver($driver = null)
    {
        return null;
    }

    /**
     * @param  string  $driver
     * @param  \Closure  $callback
     * @return $this
     */
    public function extend($driver, Closure $callback)
    {
        $this->customCreators[$driver] = $callback;

        return $this;
    }

    /**
     * @param  string  $method
     * @param  array  $parameters
     * @return mixed
     */
    public function __call($method, $parameters)
    {
        return $this->driver()->$method(...$parameters);
    }
}
