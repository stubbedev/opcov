<?php

namespace Illuminate\Events;

use Closure;

class Dispatcher
{
    /**
     * @param string|array<array-key, string> $events
     * @param Closure|string|array{class-string, string}|null $listener
     */
    public function listen($events, $listener = null): void
    {
    }

    /**
     * @param string|object $event
     * @param mixed $payload
     */
    public function dispatch($event, $payload = []): void
    {
    }
}
