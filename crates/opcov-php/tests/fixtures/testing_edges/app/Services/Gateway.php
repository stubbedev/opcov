<?php

namespace App\Services;

class Gateway
{
    public function charge(int $amount): bool
    {
        return true;
    }

    public function refund(int $amount): bool
    {
        return true;
    }

    public function settle(): void
    {
    }

    public function void(): void
    {
    }
}
