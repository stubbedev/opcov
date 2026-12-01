<?php

namespace App\Uses;

use Illuminate\Support\Collection;

class Macros
{
    public function odds(Collection $items): mixed
    {
        return $items->odds();
    }
}
