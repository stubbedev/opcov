<?php

namespace App\Http\Middleware;

class Audit
{
    public function handle($request, \Closure $next)
    {
        return $next($request);
    }
}
