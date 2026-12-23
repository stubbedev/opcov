<?php

namespace Illuminate\Support\Facades;

abstract class Facade
{
    protected static function getFacadeAccessor()
    {
        throw new \RuntimeException('Facade does not implement getFacadeAccessor method.');
    }

    public static function __callStatic($method, $args)
    {
        return null;
    }
}
