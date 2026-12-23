<?php

namespace Illuminate\Broadcasting\Broadcasters;

abstract class Broadcaster
{
    public function channel($channel, $callback, $options = [])
    {
        return $this;
    }
}
