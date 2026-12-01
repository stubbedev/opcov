<?php

namespace Illuminate\Auth\Middleware;

use Closure;

class Authorize
{
    public static function using($ability, ...$models)
    {
        return static::class.':'.implode(',', [$ability, ...$models]);
    }

    public function handle($request, Closure $next, $ability, ...$models)
    {
        return $next($request);
    }
}
