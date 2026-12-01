<?php

namespace Illuminate\Support\Facades;

/**
 * @method static mixed make(string $abstract, array $parameters = [])
 *
 * @see \Illuminate\Foundation\Application
 */
class App extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'app';
    }
}
