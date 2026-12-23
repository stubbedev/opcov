<?php

namespace App\Queue;

class Gated
{
    public static function open(): static
    {
        return new static();
    }

    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}

class Built
{
    public static function make()
    {
        return new static();
    }

    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}

class Single
{
    public function handle(object $job, \Closure $next): mixed
    {
        return $next($job);
    }
}

class Piped
{
    public function handle(object $passable, \Closure $next): mixed
    {
        return $next($passable);
    }
}
