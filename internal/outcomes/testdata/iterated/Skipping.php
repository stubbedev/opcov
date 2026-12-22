<?php

namespace App\Overlaid;

use Illuminate\Support\Collection;

final class Skipping extends Collection
{
    public function getIterator(): \Traversable
    {
        return new \ArrayIterator([]);
    }

    /** @param Collection<int, int> $ids */
    public static function iterated(Collection $ids): void
    {
        if ($ids->isEmpty()) {
            return;
        }
        foreach ($ids->all() as $listed) {
        }
        foreach ($ids as $skipped) {
        }
    }
}
