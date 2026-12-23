<?php

namespace Illuminate\Bus;

trait Queueable
{
    /**
     * @var string|null
     */
    public $connection;

    /**
     * @param  string|null  $connection
     * @return $this
     */
    public function onConnection($connection)
    {
        $this->connection = $connection;

        return $this;
    }
}
