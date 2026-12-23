<?php

namespace App\Disablers;

use Illuminate\Support\Collection;

final class SpelledEach
{
    public function run(Collection $items, string $column): void
    {
        $items->each(fn ($item) => $item);
        $items->each(strtolower(...));
        $items->each('trim');
        $items->where($column, 1);
    }
}
