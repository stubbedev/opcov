<?php

namespace App\Casts;

use App\Values\Address;
use Illuminate\Contracts\Database\Eloquent\CastsAttributes;

/** @implements CastsAttributes<Address, Address> */
final class AddressCaster implements CastsAttributes
{
    public function get($model, string $key, mixed $value, array $attributes)
    {
        return new Address();
    }

    public function set($model, string $key, mixed $value, array $attributes)
    {
        return $value;
    }
}
