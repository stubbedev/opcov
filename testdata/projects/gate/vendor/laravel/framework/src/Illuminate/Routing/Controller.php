<?php

namespace Illuminate\Routing;

abstract class Controller
{
    public function middleware($middleware, array $options = [])
    {
        return null;
    }
}
