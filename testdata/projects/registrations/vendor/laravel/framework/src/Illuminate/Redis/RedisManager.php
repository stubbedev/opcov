<?php

namespace Illuminate\Redis;

use Closure;

class RedisManager
{
    /**
     * @var array
     */
    protected $customCreators = [];

    public function __construct($app, protected $driver, protected array $config)
    {
    }

    /**
     * @param  string|null  $name
     * @return mixed
     */
    public function connection($name = null)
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
        return $this->connection()->{$method}(...$parameters);
    }
}
