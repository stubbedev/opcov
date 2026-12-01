<?php

namespace App\Queue;

class Throttle
{
    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}
