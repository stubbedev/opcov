<?php

namespace Illuminate\Contracts\Events;

interface Dispatcher
{
    /**
     * @param  \Closure|string|array  $events
     * @param  \Closure|string|array|null  $listener
     * @return void
     */
    public function listen($events, $listener = null): void;

    public function subscribe($subscriber): void;

    public function dispatch($event, $payload = [], $halt = false);

    public function until($event, $payload = []);
}
