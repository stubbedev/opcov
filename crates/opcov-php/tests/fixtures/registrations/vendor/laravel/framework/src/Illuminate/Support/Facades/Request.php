<?php

namespace Illuminate\Support\Facades;

class Request extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'request';
    }
}
