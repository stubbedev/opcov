<?php

namespace App\Http\Middleware;

use Closure;

final class Trim
{
    public function handle($request, Closure $next)
    {
        return $next($request);
    }
}
