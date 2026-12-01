<?php

namespace Illuminate\Broadcasting;

trait InteractsWithSockets
{
    public $socket;

    public function dontBroadcastToCurrentUser()
    {
        $this->socket = null;

        return $this;
    }
}
