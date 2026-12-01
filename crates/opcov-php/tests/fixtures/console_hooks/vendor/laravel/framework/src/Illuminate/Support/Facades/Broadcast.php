<?php

namespace Illuminate\Support\Facades;

/**
 * @method static \Illuminate\Broadcasting\Broadcasters\Broadcaster channel(\Illuminate\Contracts\Broadcasting\HasBroadcastChannel|string $channel, callable|string $callback, array $options = [])
 */
class Broadcast extends Facade
{
    protected static function getFacadeAccessor()
    {
        return \Illuminate\Contracts\Broadcasting\Factory::class;
    }
}
