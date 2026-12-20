<?php

namespace App\Loops;

trait Counted
{
    /** @return non-empty-array<string, int> */
    protected function counts(): array
    {
        return ['a' => 1];
    }
}
