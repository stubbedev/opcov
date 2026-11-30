<?php

namespace Illuminate\Console\Scheduling;

class Schedule
{
    public function call($callback, array $parameters = [])
    {
        return new CallbackEvent();
    }
}
