<?php

namespace Illuminate\Support;

use Closure;

abstract class MultipleInstanceManager
{
    /**
     * @var array
     */
    protected $customCreators = [];

    /**
     * @var string
     */
    protected $driverKey = 'driver';

    public function __construct(protected $app)
    {
    }

    /**
     * @return string
     */
    abstract public function getDefaultInstance();

    /**
     * @param  string  $name
     * @return array
     */
    abstract public function getInstanceConfig($name);

    /**
     * @param  string|null  $name
     * @return mixed
     */
    public function instance($name = null)
    {
        return null;
    }

    /**
     * @param  string  $name
     * @param  \Closure  $callback
     * @return $this
     */
    public function extend($name, Closure $callback)
    {
        $this->customCreators[$name] = $callback;

        return $this;
    }

    /**
     * @param  string  $method
     * @param  array  $parameters
     * @return mixed
     */
    public function __call($method, $parameters)
    {
        return $this->instance()->$method(...$parameters);
    }
}
