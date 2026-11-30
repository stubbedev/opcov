<?php

namespace App\Http\Middleware;

use Closure;

final class Removed
{
    public function handle($request, Closure $next)
    {
        return $next($request);
    }
}
