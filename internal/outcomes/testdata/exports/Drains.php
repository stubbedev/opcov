<?php

namespace App\Exports;

use Illuminate\Database\Query\Builder;
use Illuminate\Support\Collection;

final class Drains
{
    public function changed(Builder $query, ?Collection $spare, bool $flag): void
    {
        $query->chunk(100, function (Collection $rows) {
            (function () use ($rows): void {
                $rows->pop();
            })();
            foreach ($rows as $closureDrained) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            (fn () => $rows->pop())();
            foreach ($rows as $arrowDrained) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            (fn () => fn () => $rows->pop())()();
            foreach ($rows as $nestedArrowDrained) {
            }
        });
        $query->chunk(100, function (Collection $rows) use ($spare, $flag) {
            $alias = $flag ? $rows : $spare;
            $alias?->pop();
            foreach ($rows as $ternaryDrained) {
            }
        });
        $query->chunk(100, function (Collection $rows) use ($spare) {
            $alias = $spare ?? $rows;
            $alias->pop();
            foreach ($rows as $coalesceDrained) {
            }
        });
        $query->chunk(100, function (Collection $rows) use ($spare, $flag) {
            $alias = match ($flag) {
                true => $rows,
                false => $spare,
            };
            $alias?->pop();
            foreach ($rows as $matchDrained) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            unset($rows[0]);
            foreach ($rows as $unsetRow) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->keyBy($this->drain($rows)) as $drainedByArgument) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->values(...) as $ofClosure) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->filter()->values() as $filteredValue) {
            }
        });
        $query->chunk(100, function (Collection $rows) {
            foreach ([1, 2] as $pass) {
                foreach ($rows->values() as $drainedLater) {
                }
                $rows->pop();
            }
        });
    }

    public function kept(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            if ($rows->isEmpty() || $rows->count() > 100) {
                return;
            }
            foreach ($rows->keys() as $countedKey) {
            }
            foreach ($rows->all() as $ofAll) {
            }
            $rows->filter();
            $later = fn () => $rows->pop();
            $later();
        });
    }

    private function drain(Collection $rows): string
    {
        $rows->pop();
        return 'id';
    }
}
