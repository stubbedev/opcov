<?php

namespace Illuminate\Console\Scheduling;

class Schedule
{
    public function call($callback, array $parameters = [])
    {
        return new CallbackEvent();
    }

    public function command($command, array $parameters = [])
    {
        return new CallbackEvent();
    }

    public function job($job, $queue = null, $connection = null)
    {
        return new CallbackEvent();
    }
}
