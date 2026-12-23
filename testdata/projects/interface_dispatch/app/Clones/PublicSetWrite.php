<?php

namespace App\Clones;

final class PublicSetWrite
{
    public function __construct(public public(set) readonly Disk $mount)
    {
    }

    public function handle(): ?string
    {
        return $this->mount->write('public');
    }
}
