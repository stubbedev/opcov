<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void directive(string $name, callable $handler, bool $bind = false)
 * @method static void if(string $name, callable $callback)
 */
class Blade extends Facade
{
    /**
     * @return string
     */
    protected static function getFacadeAccessor()
    {
        return 'blade.compiler';
    }
}
