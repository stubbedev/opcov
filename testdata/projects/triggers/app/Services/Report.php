<?php

namespace App\Services;

final class Report
{
    public function scopeMonthly(): void
    {
    }

    public function __call(string $method, array $arguments): mixed
    {
        return null;
    }
}
