<?php

namespace Illuminate\Events;

use Illuminate\Contracts\Events\Dispatcher as DispatcherContract;

class Dispatcher implements DispatcherContract
{
    /**
     * @param  \Illuminate\Events\QueuedClosure|callable|array|class-string|string  $events
     * @param  \Illuminate\Events\QueuedClosure|callable|array|class-string|null  $listener
     * @return void
     */
    public function listen($events, $listener = null): void
    {
    }

    public function subscribe($subscriber): void
    {
    }

    public function dispatch($event, $payload = [], $halt = false)
    {
        return null;
    }

    public function until($event, $payload = [])
    {
        return null;
    }
}
