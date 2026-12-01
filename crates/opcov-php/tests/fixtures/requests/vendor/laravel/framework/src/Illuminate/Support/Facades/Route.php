<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void get(string $uri, array|string|callable|null $action = null)
 * @method static void post(string $uri, array|string|callable|null $action = null)
 *
 * @see \Illuminate\Routing\Router
 */
class Route extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'router';
    }
}
