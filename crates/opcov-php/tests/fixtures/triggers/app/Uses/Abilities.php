<?php

namespace App\Uses;

use App\Models\Ledger;
use Illuminate\Contracts\Auth\Access\Gate as GateContract;
use Illuminate\Support\Facades\Gate;

final class Abilities
{
    public function run(Ledger $ledger, GateContract $contract, Gate $facade, $anything): void
    {
        Gate::allows('update', $ledger);
        $contract->allows('update', $ledger);
        $anything->allows('update', $ledger);
        $facade->allows('update', $ledger);
        $anything::allows('update', $ledger);
    }
}
