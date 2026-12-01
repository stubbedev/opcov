<?php

namespace Illuminate\Contracts\Container;

interface Container
{
    public function get(string $id);

    public function make($abstract, array $parameters = []);

    public function call($callback, array $parameters = [], $defaultMethod = null);
}
