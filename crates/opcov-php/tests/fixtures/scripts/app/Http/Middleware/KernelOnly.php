<?php

namespace App\Http\Middleware;

use Closure;

final class KernelOnly
{
    public function handle($request, Closure $next)
    {
        return $next($request);
    }
}
