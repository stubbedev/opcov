<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void fake(array|string $jobsToFake = [])
 * @method static void assertPushed(string|\Closure $job, callable|int|null $callback = null)
 */
class Queue extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'queue';
    }
}
