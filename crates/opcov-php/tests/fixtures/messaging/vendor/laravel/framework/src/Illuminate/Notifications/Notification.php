<?php

namespace Illuminate\Notifications;

class Notification
{
    public $id;

    public $locale;

    public function broadcastOn()
    {
        return [];
    }
}
