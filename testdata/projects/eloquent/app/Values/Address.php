<?php

namespace App\Values;

use App\Casts\AddressCaster;
use Illuminate\Contracts\Database\Eloquent\Castable;

final class Address implements Castable
{
    /** @return class-string<AddressCaster> */
    public static function castUsing(array $arguments)
    {
        return AddressCaster::class;
    }

    public function city(): string
    {
        return '';
    }
}
