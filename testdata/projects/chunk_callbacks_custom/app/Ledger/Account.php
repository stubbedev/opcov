<?php

namespace App\Ledger;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

final class Account extends Model
{
    /**
     * @return \Illuminate\Database\Eloquent\Relations\HasMany<\App\Ledger\Account, $this>
     */
    public function children(): HasMany
    {
        return new HasMany();
    }
}
