<?php

namespace App\Disablers;

use Acme\Kit\DeepCopy;

final class DynamicOnVendor
{
    public function call(DeepCopy $copy, string $method): mixed
    {
        return $copy->$method();
    }
}
