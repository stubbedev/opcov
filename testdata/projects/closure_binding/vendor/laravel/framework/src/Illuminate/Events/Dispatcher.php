<?php

namespace Illuminate\Events;

class Dispatcher
{
    public function __construct($container = null)
    {
    }

    /**
     * @return array|null
     */
    public function dispatch($event, $payload = [], $halt = false)
    {
        return null;
    }
}
