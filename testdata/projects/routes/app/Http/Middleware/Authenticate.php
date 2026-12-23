<?php

namespace App\Http\Middleware;

use App\Services\Audit;

final class Authenticate
{
    public function __construct(private Audit $audit)
    {
    }

    public function handle(object $request, \Closure $next, string ...$guards): mixed
    {
        return $next($request);
    }

    public function terminate(object $request, object $response): void
    {
        $this->audit->record('terminated');
    }
}
