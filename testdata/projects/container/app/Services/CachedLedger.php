<?php

namespace App\Services;

class CachedLedger
{
    public function __construct(private readonly Ledger $inner)
    {
    }

    public function cachedOnly(): void
    {
    }
}
