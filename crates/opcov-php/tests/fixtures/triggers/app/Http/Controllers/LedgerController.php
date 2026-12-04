<?php

namespace App\Http\Controllers;

use App\Http\Middleware\CanMiddleware;
use App\Models\Ledger;
use App\Services\Report;
use Illuminate\Routing\Controllers\Middleware;

final class LedgerController
{
    public function __construct()
    {
        new Middleware('can:update,ledger');
        new CanMiddleware('can:update,ledger');
        new Report('can:update,ledger');
    }

    public function show(Ledger $ledger): void
    {
    }
}
