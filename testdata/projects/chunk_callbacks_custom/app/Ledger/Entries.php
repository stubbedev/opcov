<?php

namespace App\Ledger;

use Illuminate\Database\Eloquent\Collection;

final class Entries extends Collection
{
    public function groupBy($groupBy, $preserveKeys = false)
    {
        return $this->newInstance([]);
    }
}
