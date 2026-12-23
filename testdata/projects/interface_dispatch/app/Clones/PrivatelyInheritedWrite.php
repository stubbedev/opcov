<?php

namespace App\Clones;

use Acme\Kit\DeepCopy;

final class PrivatelyInheritedWrite extends DeepCopy
{
    public function __construct(private readonly Disk $tray)
    {
    }

    public function handle(): ?string
    {
        return $this->tray->write('privately inherited');
    }
}
