<?php

namespace Illuminate\Support\Facades;

class Auth extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'auth';
    }
}
