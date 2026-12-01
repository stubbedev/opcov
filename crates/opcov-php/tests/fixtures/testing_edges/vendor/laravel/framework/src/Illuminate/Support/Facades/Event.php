<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void fake(array|string $eventsToFake = [])
 * @method static void assertDispatched(\Closure|string $event, callable|int|null $callback = null)
 */
class Event extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'events';
    }
}
