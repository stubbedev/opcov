<?php

namespace App\Ledger;

use Illuminate\Database\Query\Builder;
use Illuminate\Support\Collection;

final class Sweeper
{
    public function sweep(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->groupBy('account_id') as $accountRows) {
                $this->post($accountRows);
            }
        });
    }

    public function valued(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->values() as $valued) {
                $this->post($valued);
            }
        });
    }

    public function nested(Account $account): void
    {
        $account->children()->chunkById(100, function (Collection $children) {
            foreach ($children as $child) {
                $this->post($child);
            }
        });
    }

    private function post(mixed $value): void
    {
    }
}
