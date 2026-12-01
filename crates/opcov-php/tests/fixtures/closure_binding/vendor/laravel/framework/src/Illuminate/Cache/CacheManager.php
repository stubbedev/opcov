<?php

namespace Illuminate\Cache;

use Closure;
use Illuminate\Support\RebindsCallbacksToSelf;

class CacheManager
{
    use RebindsCallbacksToSelf;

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
        $this->customCreators[$driver] = $this->bindCallbackToSelf($callback);

        return $this;
    }

    /**
     * @param  string  $name
     * @return array|null
     */
    protected function getConfig($name)
    {
        return null;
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
