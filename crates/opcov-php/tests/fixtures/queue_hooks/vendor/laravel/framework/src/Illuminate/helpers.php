<?php

function event(...$args)
{
    return null;
}

function dispatch($job): \Illuminate\Foundation\Bus\PendingDispatch
{
    return new \Illuminate\Foundation\Bus\PendingDispatch($job);
}

function app(?string $abstract = null): mixed
{
    return null;
}

function app_path(string $path = ''): string
{
    return $path;
}

function base_path(string $path = ''): string
{
    return $path;
}
