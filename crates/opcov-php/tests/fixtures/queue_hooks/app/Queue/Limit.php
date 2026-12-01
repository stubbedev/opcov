<?php

namespace App\Queue;

class Limit
{
    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}
