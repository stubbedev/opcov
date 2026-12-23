<?php

namespace App\Events;

use Illuminate\Broadcasting\InteractsWithBroadcasting;
use Illuminate\Broadcasting\InteractsWithSockets;
use Illuminate\Contracts\Broadcasting\ShouldBroadcast;
use Illuminate\Foundation\Events\Dispatchable;

class ShipmentMoved implements ShouldBroadcast
{
    use Dispatchable;
    use InteractsWithBroadcasting;
    use InteractsWithSockets;

    public function broadcastOn()
    {
        return [];
    }

    public function dontBroadcastToCurrentUser()
    {
        return $this;
    }

    public function broadcastVia($connection = null)
    {
        return $this;
    }
}
