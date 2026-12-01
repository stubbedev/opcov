<?php

use Illuminate\Foundation\Application;

if (! function_exists('app')) {
    /**
     * @return ($abstract is null ? \Illuminate\Foundation\Application : mixed)
     */
    function app($abstract = null, array $parameters = [])
    {
        return new Application;
    }
}

if (! function_exists('resolve')) {
    function resolve($name, array $parameters = [])
    {
        return app($name, $parameters);
    }
}

if (! function_exists('abort')) {
    function abort($code, $message = '', array $headers = [])
    {
    }
}

if (! function_exists('report')) {
    function report($exception): void
    {
    }
}

if (! function_exists('validator')) {
    function validator(array $data = [], array $rules = [], array $messages = [], array $attributes = [])
    {
        return null;
    }
}
