<?php

namespace App\Support;

use App\Exceptions\QuotaExceeded;

class QuotaPage
{
    public static function show(QuotaExceeded $exception): mixed
    {
        return null;
    }
}
