<?php

namespace App\Clones;

final class AliasedWrite
{
    public function __construct(private readonly Disk $spare)
    {
    }

    public function __clone()
    {
        $copy = $this;
        $copy->spare = new RemoteDisk();
    }

    public function handle(): ?string
    {
        return $this->spare->write('aliased');
    }
}
