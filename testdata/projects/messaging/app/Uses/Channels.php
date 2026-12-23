<?php

namespace App\Uses;

use App\Broadcasting\OrderChannel;
use Illuminate\Support\Facades\Broadcast;

final class Channels
{
    public function register(): void
    {
        Broadcast::channel('orders.{order}', OrderChannel::class);
    }
}
