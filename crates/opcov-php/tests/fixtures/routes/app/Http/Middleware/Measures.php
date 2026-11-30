<?php

namespace App\Http\Middleware;

abstract class Measures
{
    public function handle(object $request, \Closure $next): mixed
    {
        return $next($request);
    }
}
