<?php

namespace App\Disablers;

use App\Clones\RemoteDisk;

final class UnserializedElsewhere
{
    public function restore(string $data): mixed
    {
        return unserialize($data, ['allowed_classes' => [RemoteDisk::class]]);
    }

    public function scalars(string $data): mixed
    {
        return unserialize($data, ['allowed_classes' => false]);
    }
}
