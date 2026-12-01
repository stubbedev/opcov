<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void get(string $uri, array|string|callable|null $action = null)
 */
class Route extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'router';
    }
}
