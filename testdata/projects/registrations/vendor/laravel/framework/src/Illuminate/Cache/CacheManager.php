<?php

namespace Illuminate\Cache;

use Closure;

class CacheManager
{
    /**
     * @var array
     */
    protected $customCreators = [];

    public function __construct($app)
    {
    }

    /**
     * @param  string|null  $name
     * @return mixed
     */
    public function store($name = null)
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
        return $this->store()->$method(...$parameters);
    }
}
