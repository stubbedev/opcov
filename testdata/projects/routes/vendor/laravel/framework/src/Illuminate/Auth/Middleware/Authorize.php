<?php

namespace Illuminate\Auth\Middleware;

class Authorize
{
    public function handle(object $request, \Closure $next, string $ability, string ...$models): mixed
    {
        return $next($request);
    }
}
