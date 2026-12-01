<?php

namespace Illuminate\Support\Facades;

class Redis extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'redis';
    }
}
