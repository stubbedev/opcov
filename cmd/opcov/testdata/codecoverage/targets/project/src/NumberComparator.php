<?php

namespace App;

use SebastianBergmann\Comparator\ObjectComparator;

final class NumberComparator extends ObjectComparator
{
    public function weight(): int
    {
        return 7;
    }
}
