<?php

namespace Illuminate\Broadcasting;

trait InteractsWithBroadcasting
{
    public $broadcastConnection = [null];

    public function broadcastVia($connection = null)
    {
        $this->broadcastConnection = [$connection];

        return $this;
    }
}
