<?php

namespace App\Support;

class Money
{
    public static function format(float $amount): string
    {
        return number_format($amount, 2);
    }

    public static function stamp(int $value): string
    {
        return (string) $value;
    }
}
