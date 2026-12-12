<?php

namespace App\Disablers;

use Acme\Kit\DeepCopy;

final class LiteralMemberOnVendor
{
    public function call(DeepCopy $copy): mixed
    {
        return $copy->{'setValue'}();
    }
}
