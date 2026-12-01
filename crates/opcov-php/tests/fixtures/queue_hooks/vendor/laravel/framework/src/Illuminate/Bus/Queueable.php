<?php

namespace Illuminate\Bus;

trait Queueable
{
    public $middleware = [];

    public function onQueue($queue)
    {
        return $this;
    }

    public function through($middleware)
    {
        $this->middleware = (array) $middleware;

        return $this;
    }
}
