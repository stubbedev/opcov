<?php

namespace Illuminate\Support\Facades;

/**
 * @method static \Illuminate\Contracts\Auth\Guard|\Illuminate\Contracts\Auth\StatefulGuard guard(\UnitEnum|string|null $name = null)
 * @method static \Illuminate\Contracts\Auth\Authenticatable|null user()
 *
 * @see \Illuminate\Auth\AuthManager
 */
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
