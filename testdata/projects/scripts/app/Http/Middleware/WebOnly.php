<?php

namespace App\Http\Middleware;

use Closure;

final class WebOnly
{
    public function handle($request, Closure $next)
    {
        return $next($request);
    }
}
