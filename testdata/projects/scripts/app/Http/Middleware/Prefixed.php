<?php

namespace App\Http\Middleware;

use Closure;

final class Prefixed
{
    public function handle($request, Closure $next)
    {
        return $next($request);
    }
}
