<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void send(\Illuminate\Support\Collection|mixed $notifiables, mixed $notification)
 * @method static void sendNow(\Illuminate\Support\Collection|mixed $notifiables, mixed $notification, array|null $channels = null)
 */
class Notification extends Facade
{
    protected static function getFacadeAccessor()
    {
        return \Illuminate\Contracts\Notifications\Dispatcher::class;
    }
}
