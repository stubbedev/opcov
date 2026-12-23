<?php

namespace App\Http\Middleware;

class Tracked
{
    public function handle($request, \Closure $next)
    {
        return $next($request);
    }
}
