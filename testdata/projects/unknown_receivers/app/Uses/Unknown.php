<?php

namespace App\Uses;

use App\Services\Ledger;

class Unknown
{
    public function call(mixed $value): void
    {
        $value->update([]);
    }

    public function read(mixed $value): mixed
    {
        return $value->fileId;
    }

    public function named(Ledger $ledger, string $method): void
    {
        $ledger->$method([]);
    }
}
