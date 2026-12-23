<?php

namespace App\Data;

use Spatie\LaravelData\Data;

class AddressData extends Data
{
    public function __construct(public string $street)
    {
    }

    public static function rules(): array
    {
        return ['street' => ['required']];
    }

    public static function authorize(): bool
    {
        return true;
    }

    public function with(): array
    {
        return [];
    }
}
