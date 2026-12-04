<?php

namespace App\Policies;

use App\Models\Ledger;

class LedgerPolicy
{
    public function update($user, Ledger $ledger): bool
    {
        return true;
    }
}
