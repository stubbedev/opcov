<?php

namespace App\Clones;

use Acme\Kit\DeepCopy;

final class InheritedWrite extends DeepCopy
{
    public function __construct(protected readonly Disk $shelf)
    {
    }

    public function handle(): ?string
    {
        return $this->shelf->write('inherited');
    }
}
