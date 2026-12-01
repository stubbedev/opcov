<?php

namespace App\Data;

use App\Values\Discount;
use Spatie\LaravelData\Data;

class OrderData extends Data
{
    public function __construct(public Discount $discount)
    {
    }
}
