<?php

namespace App\Exports;

use Illuminate\Support\Collection;

final class Pager
{
    public function chunk(int $count, callable $callback): bool
    {
        return $callback(new Collection([]), 1) !== false;
    }
}
