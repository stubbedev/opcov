<?php

use App\Services\Ledger;

return new class
{
    public function up(): void
    {
        Ledger::record('billing migration');
    }
};
