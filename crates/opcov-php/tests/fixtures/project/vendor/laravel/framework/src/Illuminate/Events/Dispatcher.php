<?php

namespace Illuminate\Events;

use Illuminate\Contracts\Events\Dispatcher as DispatcherContract;

class Dispatcher implements DispatcherContract
{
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
