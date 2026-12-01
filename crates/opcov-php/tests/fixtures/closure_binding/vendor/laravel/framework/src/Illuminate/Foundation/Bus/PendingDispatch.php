<?php

namespace Illuminate\Foundation\Bus;

class PendingDispatch
{
    public function __construct(protected $job)
    {
    }

    /**
     * @param  string|null  $connection
     * @return $this
     */
    public function onConnection($connection)
    {
        return $this;
    }
}
