<?php

namespace App\Queue;

class Held
{
    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}
