<?php

declare(strict_types=1);

if (! function_exists('describe')) {
    function describe(string $description, Closure $tests): mixed
    {
        return null;
    }
}

if (! function_exists('uses')) {
    function uses(string ...$classAndTraits): mixed
    {
        return null;
    }
}

if (! function_exists('pest')) {
    function pest(): mixed
    {
        return null;
    }
}

if (! function_exists('test')) {
    function test(?string $description = null, ?Closure $closure = null): mixed
    {
        return null;
    }
}

if (! function_exists('it')) {
    function it(string $description, ?Closure $closure = null): mixed
    {
        return null;
    }
}

if (! function_exists('beforeEach')) {
    function beforeEach(?Closure $closure = null): mixed
    {
        return null;
    }
}

if (! function_exists('beforeAll')) {
    function beforeAll(Closure $closure): void
    {
    }
}
