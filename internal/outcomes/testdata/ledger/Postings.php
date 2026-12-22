<?php

namespace App\Ledger;

use Illuminate\Database\Query\Builder;
use Illuminate\Support\Collection;

final class Postings
{
    public function post(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->keyBy('id') as $overridden) {
            }
        });
    }
}
