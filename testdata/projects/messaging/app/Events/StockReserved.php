<?php

namespace App\Events;

use Illuminate\Contracts\Broadcasting\ShouldBroadcast;
use Illuminate\Contracts\Queue\ShouldBeUnique;

class StockReserved implements ShouldBroadcast, ShouldBeUnique
{
    public function broadcastOn()
    {
        return [];
    }

    public function uniqueId()
    {
        return '';
    }
}
