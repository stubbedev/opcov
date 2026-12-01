<?php

namespace Illuminate\Support\Facades;

/**
 * @method static void fake()
 * @method static void assertSentTo(mixed $notifiable, \Closure|string $notification, callable|null $callback = null)
 */
class Notification extends Facade
{
    protected static function getFacadeAccessor()
    {
        return 'Illuminate\\Notifications\\ChannelManager';
    }
}
