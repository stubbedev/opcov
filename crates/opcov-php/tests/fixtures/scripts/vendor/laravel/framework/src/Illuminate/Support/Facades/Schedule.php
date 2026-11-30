<?php

namespace Illuminate\Support\Facades;

/**
 * @method static \Illuminate\Console\Scheduling\CallbackEvent call(string|callable $callback, array $parameters = [])
 */
class Schedule extends Facade
{
    protected static function getFacadeAccessor()
    {
        return \Illuminate\Console\Scheduling\Schedule::class;
    }
}
