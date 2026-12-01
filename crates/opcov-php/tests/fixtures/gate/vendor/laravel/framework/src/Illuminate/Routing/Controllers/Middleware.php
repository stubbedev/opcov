<?php

namespace Illuminate\Routing\Controllers;

use Closure;

class Middleware
{
    public function __construct(public Closure|string|array $middleware, public ?array $only = null, public ?array $except = null)
    {
    }
}
