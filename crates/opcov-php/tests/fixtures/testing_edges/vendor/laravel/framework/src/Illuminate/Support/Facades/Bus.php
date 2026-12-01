<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void fake(array|string $jobsToFake = [])
 * @method static void assertDispatched(string|\Closure $command, callable|int|null $callback = null)
 */
class Bus extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'Illuminate\\Contracts\\Bus\\Dispatcher';
    }
}
