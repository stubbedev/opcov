<?php

namespace Illuminate\Foundation\Configuration;

class Middleware
{
    public function prepend(array|string $middleware)
    {
        return $this;
    }

    public function append(array|string $middleware)
    {
        return $this;
    }

    public function remove(array|string $middleware)
    {
        return $this;
    }

    public function replace(string $search, array|string $replace)
    {
        return $this;
    }

    public function use(array $middleware)
    {
        return $this;
    }

    public function group(string $group, array $middleware)
    {
        return $this;
    }

    public function web(array|string $append = [], array|string $prepend = [], array|string $remove = [], array $replace = [])
    {
        return $this;
    }
}
