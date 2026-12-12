<?php

namespace App\Disablers;

function remember(callable $callback): string
{
    return 'remembered';
}

final class OwnCallableFunction
{
    public function keep(string $name): string
    {
        return remember($name);
    }
}
