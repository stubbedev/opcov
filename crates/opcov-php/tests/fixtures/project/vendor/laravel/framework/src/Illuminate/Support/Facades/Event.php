<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void listen(\Closure|string|array $events, \Closure|string|array|null $listener = null)
 * @method static void subscribe(object|string $subscriber)
 * @method static mixed dispatch(string|object $event, mixed $payload = [], bool $halt = false)
 * @method static mixed until(string|object $event, mixed $payload = [])
 */
class Event extends Facade
{
}
