<?php

namespace App\Disablers;

use App\Clones\RelabelledWrite;

final class UnserializedClass
{
    public function restore(string $data): mixed
    {
        return unserialize($data, ['allowed_classes' => [RelabelledWrite::class]]);
    }
}
