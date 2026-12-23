<?php

namespace App\Disablers;

use Closure;

final class ClosureOrName
{
    public function copy(Closure|string $copy, object $object): object
    {
        return $copy($object);
    }
}
