<?php

namespace Illuminate\Queue;

use Closure;

class QueueManager
{
    /**
     * @var array
     */
    protected $connectors = [];

    public function __construct(protected $app)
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
     * @param  \Closure  $resolver
     * @return void
     */
    public function extend($driver, Closure $resolver)
    {
        $this->addConnector($driver, $resolver);
    }

    /**
     * @param  string  $driver
     * @param  \Closure  $resolver
     * @return void
     */
    public function addConnector($driver, Closure $resolver)
    {
        $this->connectors[$driver] = $resolver;
    }

    /**
     * @param  string  $method
     * @param  array  $parameters
     * @return mixed
     */
    public function __call($method, $parameters)
    {
        return $this->connection()->$method(...$parameters);
    }
}
