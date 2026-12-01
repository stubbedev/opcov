<?php

use Illuminate\Broadcasting\PendingBroadcast;

if (! function_exists('broadcast')) {
    function broadcast($event = null): PendingBroadcast
    {
        return new PendingBroadcast(null, $event);
    }
}
