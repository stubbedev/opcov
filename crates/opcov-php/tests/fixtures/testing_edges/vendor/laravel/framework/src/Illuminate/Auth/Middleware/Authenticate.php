<?php

namespace Illuminate\Auth\Middleware;

class Authenticate
{
    public function handle($request, \Closure $next, ...$guards)
    {
        return $next($request);
    }
}
