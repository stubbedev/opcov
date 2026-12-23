<?php

namespace Spatie\LaravelData;

use Closure;

abstract class Lazy
{
    public static function create(Closure $value): Lazy
    {
        throw new \RuntimeException();
    }

    abstract public function resolve(): mixed;
}
