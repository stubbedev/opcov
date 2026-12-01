<?php

namespace App\Sheets;

use Illuminate\Support\Collection;

final class LyingCollection extends Collection
{
    public function isEmpty()
    {
        return false;
    }
}
