<?php

if (! function_exists('throw_if')) {
    function throw_if($condition, $exception = 'RuntimeException', ...$parameters)
    {
        return $condition;
    }
}

if (! function_exists('collect')) {
    function collect($value = []): \Illuminate\Support\Collection
    {
        return new \Illuminate\Support\Collection($value);
    }
}

if (! function_exists('request')) {
    function request($key = null, $default = null): \Illuminate\Http\Request
    {
        return new \Illuminate\Http\Request();
    }
}
