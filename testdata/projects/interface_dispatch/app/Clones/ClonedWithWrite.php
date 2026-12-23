<?php

namespace App\Clones;

final class ClonedWithWrite
{
    public function __construct(private readonly Disk $disk)
    {
    }

    public function remote(): self
    {
        return clone($this, ['disk' => new RemoteDisk()]);
    }

    public function handle(): ?string
    {
        return $this->disk->write('cloned');
    }
}
