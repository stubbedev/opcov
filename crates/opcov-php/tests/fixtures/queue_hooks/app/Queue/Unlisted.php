<?php

namespace App\Queue;

class Unlisted
{
    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}
