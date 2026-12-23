<?php

namespace Illuminate\Support\Facades;

class Queue extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'queue';
    }
}
