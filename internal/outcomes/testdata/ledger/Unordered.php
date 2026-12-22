<?php

namespace App\Ledger;

use Illuminate\Database\Eloquent\Builder;

final class Unordered extends Builder
{
    public function chunkByIdDesc($count, callable $callback, $column = null, $alias = null)
    {
        return $callback(collect([]), 1) !== false;
    }
}
