<?php

namespace Illuminate\Support\Facades;

class Log extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'log';
    }
}
