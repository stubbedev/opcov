<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void component(string $class, string|null $alias = null, string $prefix = '')
 * @method static void directive(string $name, callable $handler)
 * @method static void if(string $name, callable $callback)
 */
class Blade extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'blade.compiler';
    }
}
