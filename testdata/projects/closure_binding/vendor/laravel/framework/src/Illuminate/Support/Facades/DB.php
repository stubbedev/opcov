<?php

namespace Illuminate\Support\Facades;

class DB extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'db';
    }
}
