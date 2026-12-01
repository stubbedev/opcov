<?php

namespace Illuminate\Notifications;

trait RoutesNotifications
{
    public function notify($instance)
    {
    }

    public function notifyNow($instance, ?array $channels = null)
    {
    }

    public function routeNotificationFor($driver, $notification = null)
    {
        return null;
    }
}
