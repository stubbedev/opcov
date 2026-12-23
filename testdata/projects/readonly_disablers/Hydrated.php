<?php

namespace App\Disablers;

use App\Clones\Disk;

final class Hydrated
{
    public function restore(object $serializer, string $json): mixed
    {
        return $serializer->deserialize($json, Disk::class, 'json');
    }
}
