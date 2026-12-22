<?php

namespace App\Ledger;

use Illuminate\Support\Collection;

final class Drained extends Collection
{
    public function keyBy($keyBy)
    {
        return $this->newInstance([]);
    }
}
