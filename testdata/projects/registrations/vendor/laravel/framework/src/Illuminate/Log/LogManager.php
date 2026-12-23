<?php

namespace Illuminate\Log;

use Closure;

class LogManager
{
    /**
     * @var array
     */
    protected $customCreators = [];

    public function __construct(protected $app)
    {
    }

    /**
     * @param  string|null  $channel
     * @return mixed
     */
    public function channel($channel = null)
    {
        return $this->driver($channel);
    }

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
        $this->customCreators[$driver] = $callback->bindTo($this, $this);

        return $this;
    }

    /**
     * @param  string|\Stringable  $message
     */
    public function info($message, array $context = []): void
    {
        $this->driver()->info($message, $context);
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
