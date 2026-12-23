<?php

namespace App\Disablers;

use Illuminate\Support\Collection;

final class RuntimeEachUnknown
{
    public function run(object $holder, string $suffix): ?Collection
    {
        $name = 'clo' . $suffix;
        $holder->items()->each($name);

        return null;
    }
}
