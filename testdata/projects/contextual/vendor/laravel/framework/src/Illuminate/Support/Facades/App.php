<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void bind(\Closure|string $abstract, \Closure|string|null $concrete = null, bool $shared = false)
 * @method static void singleton(\Closure|string $abstract, \Closure|string|null $concrete = null)
 * @method static object|mixed make(string $abstract, array $parameters = [])
 *
 * @see \Illuminate\Foundation\Application
 */
class App extends Facade
{
    /**
     * Get the registered name of the component.
     *
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'app';
    }
}
