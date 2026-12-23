<?php

namespace App\Events;

use Illuminate\Contracts\Broadcasting\ShouldBroadcast;
use Illuminate\Contracts\Queue\ShouldBeUnique;

class Pinged implements ShouldBroadcast, ShouldBeUnique
{
    public function broadcastOn(): array
    {
        return [];
    }

    public function uniqueId(): string
    {
        return 'ping';
    }
}

class Ponged implements ShouldBroadcast
{
    public function broadcastOn(): array
    {
        return [];
    }

    public function uniqueId(): string
    {
        return 'pong';
    }
}
