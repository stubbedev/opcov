<?php

namespace Illuminate\Container;

class Container
{
    /**
     * @return static
     */
    public static function getInstance()
    {
        return new static;
    }

    /**
     * @template TClass of object
     *
     * @param  string|class-string<TClass>  $abstract
     * @return ($abstract is class-string<TClass> ? TClass : mixed)
     */
    public function make($abstract, array $parameters = [])
    {
        return null;
    }
}
