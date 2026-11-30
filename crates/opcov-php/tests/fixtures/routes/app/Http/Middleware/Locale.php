<?php

namespace App\Http\Middleware;

final class Locale
{
    public function __invoke(object $request, \Closure $next): mixed
    {
        return $next($request);
    }
}
