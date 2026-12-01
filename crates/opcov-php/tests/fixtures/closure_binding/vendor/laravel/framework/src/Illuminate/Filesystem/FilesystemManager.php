<?php

namespace Illuminate\Filesystem;

use Closure;

class FilesystemManager
{
    /**
     * @var array
     */
    protected $customCreators = [];

    public function __construct(protected $app)
    {
    }

    /**
     * @param  string|null  $name
     * @return \Illuminate\Filesystem\Filesystem
     */
    public function drive($name = null)
    {
        return $this->disk($name);
    }

    /**
     * @param  string|null  $name
     * @return \Illuminate\Filesystem\Filesystem
     */
    public function disk($name = null)
    {
        return new Filesystem();
    }

    /**
     * @return \Illuminate\Filesystem\Filesystem
     */
    public function cloud()
    {
        return $this->disk();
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
        return $this->disk()->$method(...$parameters);
    }
}
