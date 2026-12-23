<?php

namespace App\Clones;

final class ReinitialisedWrite
{
    public function __construct(private readonly Disk $storage)
    {
    }

    public function __clone()
    {
        $this->storage = new RemoteDisk();
    }

    public function handle(): ?string
    {
        return $this->storage->write('reinitialised');
    }
}
