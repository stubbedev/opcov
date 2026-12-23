<?php

namespace App\Events;

use Illuminate\Contracts\Broadcasting\ShouldBroadcast;
use Illuminate\Foundation\Events\Dispatchable;

class OrderUpdated implements ShouldBroadcast
{
    use Dispatchable;

    public function broadcastOn()
    {
        return [];
    }

    public function broadcastAs()
    {
        return 'order.updated';
    }

    public function broadcastWith()
    {
        return [];
    }

    public function broadcastWhen()
    {
        return true;
    }

    public function uniqueId()
    {
        return '';
    }
}
