<?php

namespace App\Disablers;

use App\Clones\RelabelledWrite;
use App\Clones\RemoteDisk;
use Closure;

final class ClosureBind
{
    public function remount(RelabelledWrite $object): void
    {
        $remount = Closure::bind(function (): void {
            $this->volume = new RemoteDisk();
        }, $object, RelabelledWrite::class);
        $remount();
    }
}
