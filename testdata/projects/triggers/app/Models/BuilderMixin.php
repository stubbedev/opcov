<?php

namespace App\Models;

final class BuilderMixin
{
    public function mixed(): callable
    {
        return fn () => null;
    }
}
