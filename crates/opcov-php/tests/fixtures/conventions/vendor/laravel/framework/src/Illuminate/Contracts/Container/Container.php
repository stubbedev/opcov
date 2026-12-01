<?php

namespace Illuminate\Contracts\Container;

interface Container
{
    public function make(string $abstract, array $parameters = []): mixed;

    /**
     * @param  callable|string  $callback
     * @param  array<string, mixed>  $parameters
     * @param  string|null  $defaultMethod
     * @return mixed
     */
    public function call($callback, array $parameters = [], $defaultMethod = null);
}
