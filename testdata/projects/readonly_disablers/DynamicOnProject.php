<?php

namespace App\Disablers;

use App\Clones\RemoteDisk;

final class DynamicOnProject
{
    public function call(RemoteDisk $disk, string $method): mixed
    {
        return $disk->$method('label');
    }
}
