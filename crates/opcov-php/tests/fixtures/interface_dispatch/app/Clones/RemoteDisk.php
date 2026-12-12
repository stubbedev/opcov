<?php

namespace App\Clones;

class RemoteDisk extends Disk
{
    public function write(string $name): ?string
    {
        return 'remote:' . $name;
    }
}
