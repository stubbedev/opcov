<?php

namespace App\Exports;

use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Support\Collection;

final class Groups
{
    private const string CLIENT = 'client_id';

    public function grouped(InvoiceQuery $query, string $key): void
    {
        $query->chunk(100, function (Collection $rows) use ($key) {
            foreach ($rows->values()->groupBy(self::CLIENT, true)->map(fn ($group) => $group)->values() as $byConstant) {
            }
            foreach ($rows->groupBy('lines.*.sku') as $byNested) {
            }
            foreach ($rows->groupBy($key) as $byVariable) {
            }
            foreach ($rows->groupBy([]) as $byNothing) {
            }
            foreach ($rows->groupBy(fn ($row) => []) as $byCallback) {
            }
            foreach ($rows->groupBy(...['client_id']) as $byUnpacked) {
            }
            foreach ($rows->groupBy(preserveKeys: 'client_id', groupBy: fn ($row) => []) as $byNamed) {
            }
            foreach ($rows->map(fn ($row): Invoice => $row)->groupBy('client_id') as $byMapped) {
            }
            foreach ($rows->groupBy('client_id')->groupBy('client_id') as $byGroup) {
            }
        });
    }

    /** @param HasMany<Invoice, Customer> $relation */
    public function relation(HasMany $relation): void
    {
        $relation->chunk(100, function (Collection $rows) {
            foreach ($rows as $relationRow) {
            }
            foreach ($rows->filter() as $relationFiltered) {
            }
        });
        $relation->paginated(100, function (Collection $rows) {
            foreach ($rows as $notChunked) {
            }
        });
    }
}
