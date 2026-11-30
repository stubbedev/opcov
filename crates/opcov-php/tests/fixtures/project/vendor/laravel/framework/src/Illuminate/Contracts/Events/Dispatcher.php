<?php

namespace Illuminate\Contracts\Events;

interface Dispatcher
{
    public function listen($events, $listener = null): void;

    public function subscribe($subscriber): void;

    public function dispatch($event, $payload = [], $halt = false);

    public function until($event, $payload = []);
}
