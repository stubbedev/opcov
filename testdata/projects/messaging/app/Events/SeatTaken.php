<?php

namespace App\Events;

use Illuminate\Broadcasting\InteractsWithSockets;
use Illuminate\Contracts\Broadcasting\ShouldBroadcast;

class SeatTaken implements ShouldBroadcast
{
    use InteractsWithSockets;

    public function broadcastOn()
    {
        return [];
    }

    public function dontBroadcastToCurrentUser()
    {
        return $this;
    }
}
