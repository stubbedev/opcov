<?php

namespace Illuminate\Database;

class DatabaseManager
{
    /**
     * @var array
     */
    protected $extensions = [];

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
     * @param  string  $name
     * @param  callable  $resolver
     * @return void
     */
    public function extend($name, callable $resolver)
    {
        $this->extensions[$name] = $resolver;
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
