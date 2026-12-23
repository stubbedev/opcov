<?php

namespace App\Disablers;

final class CloneSpread
{
    /**
     * @param array{object, array<string, mixed>} $arguments
     */
    public function copy(array $arguments): object
    {
        return clone(...$arguments);
    }
}
