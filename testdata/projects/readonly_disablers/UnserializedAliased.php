<?php

namespace App\Disablers;

use function unserialize as restore;

final class UnserializedAliased
{
    public function restore(string $data): mixed
    {
        return restore($data);
    }
}
