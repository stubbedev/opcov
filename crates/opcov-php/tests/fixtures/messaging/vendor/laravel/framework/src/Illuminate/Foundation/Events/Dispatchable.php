<?php

namespace Illuminate\Foundation\Events;

trait Dispatchable
{
    public static function dispatch(...$arguments)
    {
        return null;
    }

    /**
     * @return \Illuminate\Broadcasting\PendingBroadcast
     */
    public static function broadcast(...$arguments)
    {
        return null;
    }
}
