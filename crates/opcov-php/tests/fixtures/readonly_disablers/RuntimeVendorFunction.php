<?php

namespace App\Disablers;

use function Acme\Kit\retry;

final class RuntimeVendorFunction
{
    public function run(string $suffix): mixed
    {
        return retry('clo' . $suffix);
    }
}
