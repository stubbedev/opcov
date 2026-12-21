<?php

namespace App\Exports;

use Illuminate\Database\Eloquent\Builder as EloquentBuilder;
use Illuminate\Database\Query\Builder;
use Illuminate\Support\Collection;

final class Exporter
{
    public function grouped(InvoiceQuery $query): void
    {
        $query->chunkById(500, function (Collection $rows): void {
            foreach ($rows->groupBy('client_id') as $clientRows) {
                $this->send($clientRows);
            }
        }, 'invoices.id', 'id');
    }

    public function genericGrouped(GenericInvoiceQuery $query): void
    {
        $query->chunkById(500, function (Collection $rows): void {
            foreach ($rows->groupBy('client_id') as $genericClientRows) {
                $this->send($genericClientRows);
            }
        }, 'invoices.id', 'id');
    }

    public function resumed(InvoiceQuery $query): bool
    {
        $resumed = false;
        $query->chunkById(500, static function (Collection $invoices) use (&$resumed): void {
            foreach ($invoices as $resumedRow) {
                $resumed = $resumedRow !== null;
            }
        }, 'invoices.id', 'id');

        return $resumed;
    }

    public function refiltered(InvoiceQuery $query): int
    {
        $seen = 0;
        $query->chunkById(500, function (Collection $invoices) use (&$seen): void {
            $invoices = $invoices->filter(fn ($invoice) => $invoice !== null);
            foreach ($invoices as $refilteredRow) {
                $seen++;
            }
        });

        return $seen;
    }

    public function plain(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows as $row) {
                $this->send($row);
            }
        });
    }

    public function untyped(Builder $query): void
    {
        $query->chunk(100, function ($rows) {
            foreach ($rows as $untypedRow) {
                $this->send($untypedRow);
            }
        });
    }

    public function mapped(EloquentBuilder $query): void
    {
        $query->chunkByIdDesc(100, function (Collection $invoices) {
            foreach ($invoices->map(fn ($invoice) => $invoice->number) as $number) {
                $this->send($number);
            }
        });
    }

    public function keyed(Builder $query): void
    {
        $query->orderedChunkById(100, function (Collection $rows, int $page) {
            $first = $page === 1;
            foreach ($rows->keyBy('id')->values() as $keyed) {
                $this->send($keyed);
            }
        });
    }

    public function named(Builder $query): void
    {
        $query->chunk(callback: function (Collection $rows) {
            foreach ($rows->values() as $named) {
                $this->send($named);
            }
        }, count: 100);
    }

    public function filtered(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->filter(fn ($row) => $row->paid) as $paid) {
                $this->send($paid);
            }
        });
    }

    public function reassigned(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            $rows = $rows->filter(fn ($row) => $row->paid);
            foreach ($rows as $kept) {
                $this->send($kept);
            }
        });
    }

    public function disturbed(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            $this->send($rows);
            foreach ($rows as $afterCall) {
                $this->send($afterCall);
            }
        });
    }

    public function partitioned(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            [$paid, $open] = $rows->partition(fn ($row) => $row->paid);
            foreach ($paid as $side) {
                $this->send($side);
            }
        });
    }

    public function wildcard(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            foreach ($rows->groupBy('lines.*.sku') as $bySku) {
                $this->send($bySku);
            }
        });
    }

    public function paged(Pager $pager): void
    {
        $pager->chunk(100, function (Collection $rows) {
            foreach ($rows as $paged) {
                $this->send($paged);
            }
        });
    }

    public function stored(Builder $query): void
    {
        $callback = function (Collection $rows) {
            foreach ($rows as $stored) {
                $this->send($stored);
            }
        };
        $query->chunk(100, $callback);
    }

    public function single(Builder $query): void
    {
        $query->each(function ($row) {
            foreach ($row->lines as $line) {
                $this->send($line);
            }
        });
    }

    public function lazily(Builder $query): void
    {
        foreach ($query->lazy() as $lazyRow) {
            $this->send($lazyRow);
        }
    }

    public function nested(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            try {
                foreach ($rows as $tried) {
                    $this->send($tried);
                }
            } finally {
                $this->send(null);
            }
        });
    }

    public function referenced(Builder $query): void
    {
        $query->chunk(100, function (Collection &$rows) {
            foreach ($rows as $byReference) {
                $this->send($byReference);
            }
        });
    }

    public function statuses(Builder $query): void
    {
        $query->chunk(100, function ($rows) {
            foreach ($rows->groupBy('status') as $byStatus) {
                $this->send($byStatus);
            }
        });
    }

    public function tagged(EloquentBuilder $query): void
    {
        $query->chunk(100, function (Collection $receipts) {
            foreach ($receipts->groupBy('tags') as $byTags) {
                $this->send($byTags);
            }
        });
    }

    public function receipts(ReceiptQuery $query): void
    {
        $query->chunk(100, function (Collection $receipts) {
            foreach ($receipts->groupBy('tags') as $byReceiptTags) {
                $this->send($byReceiptTags);
            }
        });
    }

    public function branched(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows, int $page) {
            if ($page > 1) {
                foreach ($rows->values() as $later) {
                    $this->send($later);
                }
            }
        });
    }

    public function passes(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            $last = null;
            foreach ([1, 2] as $pass) {
                foreach ($rows as $passRow) {
                    $last = $passRow;
                }
            }
            $this->send($last);
        });
    }

    public function polled(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            while ($this->more()) {
                foreach ($rows as $polledRow) {
                    $this->send($polledRow);
                }
            }
        });
    }

    public function caught(Builder $query): void
    {
        $query->chunk(100, function (Collection $rows) {
            try {
                $this->send(null);
            } catch (\RuntimeException $exception) {
                foreach ($rows as $recovered) {
                    $this->send($recovered);
                }
            }
        });
    }

    public function related(Customer $customer): void
    {
        $customer->invoices()->chunkById(100, function (Collection $invoices) {
            foreach ($invoices->groupBy('client_id') as $related) {
                $this->send($related);
            }
        });
    }

    public function headings(Collection $columns): void
    {
        foreach ($this->headingsOf($columns) as $heading) {
            $this->send($heading);
        }
    }

    private function headingsOf(Collection $columns): array
    {
        if ($columns->isEmpty()) {
            return ['none'];
        }
        return $columns->map(fn ($column) => $column)->values()->all();
    }

    private function more(): bool
    {
        return false;
    }

    private function send(mixed $value): void
    {
    }

    public function pastAnUnset(Collection $pastAnUnset, int $other): void
    {
        if ($pastAnUnset->isEmpty()) {
            return;
        }
        unset($other);
        foreach ($pastAnUnset as $pastAnUnsetRow) {
        }
    }

    public function pastAWrite(Collection $pastAWrite): void
    {
        if ($pastAWrite->isEmpty()) {
            return;
        }
        $pastAWrite = new Collection();
        foreach ($pastAWrite as $pastAWriteRow) {
        }
    }

    public function pastACall(Collection $pastACall): void
    {
        if ($pastACall->isEmpty()) {
            return;
        }
        $this->send(1);
        foreach ($pastACall as $pastACallRow) {
        }
    }

    public function pastAReference(Collection $pastAReference): void
    {
        if ($pastAReference->isEmpty()) {
            return;
        }
        $alias = &$pastAReference;
        unset($alias);
        foreach ($pastAReference as $pastAReferenceRow) {
        }
    }

    public function rereadGuarded(Collection $rereadGuarded): void
    {
        if ($rereadGuarded->isEmpty()) {
            return;
        }
        if ($rereadGuarded) {
        }
        foreach ($rereadGuarded as $rereadGuardedRow) {
        }
    }

    public function unsetArrayElement(
        Collection $passes,
        TemplateRoot $templateRoot,
        array $targetFoldersBySourceId,
    ): void {
        if ($passes->isEmpty()) {
            return;
        }
        foreach ($passes as $beforeArrayUnset) {
        }
        unset($targetFoldersBySourceId[$templateRoot->id]);
        foreach ($passes as $pastAnArrayUnsetRow) {
        }
    }

    public function unsetArrayAccessElement(
        Collection $kept,
        Collection $entries,
        int $id,
    ): void {
        if ($kept->isEmpty()) {
            return;
        }
        unset($entries[$id]);
        foreach ($kept as $pastAnArrayAccessUnsetRow) {
        }
    }
}
