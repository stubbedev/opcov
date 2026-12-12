<?php

namespace App\Disablers;

use App\Clones\RemoteDisk;

use function unserialize as restore;

final class UnserializedAliasedElsewhere
{
    public function restore(string $data): mixed
    {
        return restore($data, ['allowed_classes' => [RemoteDisk::class]]);
    }
}
