<?php

namespace App\Disablers;

use Illuminate\Support\Collection;

final class RuntimeEach
{
    public function run(Collection $items, string $suffix): void
    {
        $name = 'clo' . $suffix;
        $items->each($name);
    }
}
