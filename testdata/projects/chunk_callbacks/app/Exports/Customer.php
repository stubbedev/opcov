<?php

namespace App\Exports;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

final class Customer extends Model
{
    /**
     * @return \Illuminate\Database\Eloquent\Relations\HasMany<\App\Exports\Invoice, $this>
     */
    public function invoices(): HasMany
    {
        return new HasMany();
    }
}
