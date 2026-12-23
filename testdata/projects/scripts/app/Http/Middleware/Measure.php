<?php

namespace App\Http\Middleware;

use Closure;

final class Measure
{
    public function __construct()
    {
    }

    public function handle($request, Closure $next)
    {
        return $next($request);
    }

    public function terminate($request, $response): void
    {
    }
}
