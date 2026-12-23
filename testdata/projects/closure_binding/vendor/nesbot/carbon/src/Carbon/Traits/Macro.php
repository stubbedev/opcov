<?php

namespace Carbon\Traits;

trait Macro
{
    public static function macro(string $name, ?callable $macro): void
    {
    }

    public static function hasMacro(string $name): bool
    {
        return false;
    }

    public function __call(string $method, array $parameters): mixed
    {
        return null;
    }

    public static function __callStatic(string $method, array $parameters): mixed
    {
        return null;
    }
}
