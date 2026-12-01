<?php

namespace App\Models;

use Illuminate\Database\Eloquent\BroadcastsEvents;
use Illuminate\Database\Eloquent\Model;

class Order extends Model
{
    use BroadcastsEvents;

    public function broadcastOn($event)
    {
        return [$this];
    }

    public function broadcastWith($event)
    {
        return [];
    }
}
