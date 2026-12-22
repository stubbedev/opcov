<?php

namespace App\Sub;

use App\Child;

final class Deep extends Child
{
    public function deep(): int
    {
        return 42;
    }
}
