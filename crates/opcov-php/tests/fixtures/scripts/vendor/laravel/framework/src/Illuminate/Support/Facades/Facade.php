<?php

namespace Illuminate\Support\Facades;

abstract class Facade
{
    public static function __callStatic($method, $args)
    {
        return null;
    }
}
