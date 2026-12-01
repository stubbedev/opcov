<?php

namespace Illuminate\Support\Facades;

class Cache extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'cache';
    }
}
