<?php

namespace App\Clones;

use Acme\Kit\Copies;

final class TraitedWrite
{
    use Copies;

    public function __construct(private readonly Disk $bin)
    {
    }

    public function handle(): ?string
    {
        return $this->bin->write('traited');
    }
}
