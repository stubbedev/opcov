<?php

namespace Illuminate\Routing;

abstract class Controller
{
    protected array $middleware = [];

    public function middleware(string $middleware): void
    {
        $this->middleware[] = ['middleware' => $middleware, 'options' => []];
    }

    public function getMiddleware(): array
    {
        return $this->middleware;
    }
}
