<?php

namespace App;

class Foo
{
    public const LIMIT = 3;

    public function bar(int $x): int
    {
        return $x + 1;
    }

    public function baz(): array
    {
        return [fn () => 1];
    }
}
