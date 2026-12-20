<?php

namespace Illuminate\Container;

use Illuminate\Contracts\Container\Container as ContainerContract;

class Container implements ContainerContract
{
    public function get(string $id)
    {
        return $this->make($id);
    }

    public function make($abstract, array $parameters = [])
    {
        return null;
    }

    public function call($callback, array $parameters = [], $defaultMethod = null)
    {
        return null;
    }

    public function alias($abstract, $alias)
    {
    }
}
