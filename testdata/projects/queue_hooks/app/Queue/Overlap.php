<?php

namespace App\Queue;

class Overlap
{
    public function expireAfter(int $seconds): static
    {
        return $this;
    }

    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}
