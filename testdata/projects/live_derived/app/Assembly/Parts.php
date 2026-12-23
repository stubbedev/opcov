<?php

namespace App\Assembly;

use App\Reports\Report;

final class Parts
{
    public function part()
    {
        return new Report();
    }
}
