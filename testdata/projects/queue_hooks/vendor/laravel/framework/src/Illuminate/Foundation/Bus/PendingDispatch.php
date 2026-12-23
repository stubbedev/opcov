<?php

namespace Illuminate\Foundation\Bus;

class PendingDispatch
{
    protected $job;

    public function __construct($job)
    {
        $this->job = $job;
    }

    /**
     * @return $this
     */
    public function onQueue($queue)
    {
        $this->job->onQueue($queue);

        return $this;
    }

    public function __call($method, $parameters)
    {
        $this->job->{$method}(...$parameters);

        return $this;
    }
}
