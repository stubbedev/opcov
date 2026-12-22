<?php

namespace App\Ledger;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Collection;

final class Descending
{
    /** @param Builder<Account> $query */
    public function sweep(Builder $query): void
    {
        $query->chunkByIdDesc(100, function (Collection $rows) {
            foreach ($rows as $replacedRow) {
            }
        });
        $query->chunkById(100, function (Collection $rows) {
            foreach ($rows as $ascendingRow) {
            }
        });
    }
}
