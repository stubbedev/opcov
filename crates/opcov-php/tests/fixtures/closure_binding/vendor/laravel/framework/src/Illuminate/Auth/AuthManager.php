<?php

namespace Illuminate\Auth;

use Closure;

class AuthManager
{
    /**
     * @var array
     */
    protected $customCreators = [];

    /**
     * @var array
     */
    protected $customProviderCreators = [];

    public function __construct(protected $app)
    {
    }

    /**
     * @param  string|null  $name
     * @return mixed
     */
    public function guard($name = null)
    {
        return null;
    }

    /**
     * @param  string  $driver
     * @param  callable  $callback
     * @return $this
     */
    public function viaRequest($driver, callable $callback)
    {
        return $this->extend($driver, function () use ($callback) {
            return $callback;
        });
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
     * @param  string  $name
     * @param  \Closure  $callback
     * @return $this
     */
    public function provider($name, Closure $callback)
    {
        $this->customProviderCreators[$name] = $callback;

        return $this;
    }

    /**
     * @param  string  $method
     * @param  array  $parameters
     * @return mixed
     */
    public function __call($method, $parameters)
    {
        return $this->guard()->{$method}(...$parameters);
    }
}
