<?php

namespace App\Disablers;

final class Unserialized
{
    public function restore(string $data): mixed
    {
        return unserialize($data);
    }
}
