<?php

namespace App\Disablers;

use App\Clones\RelabelledWrite;
use App\Clones\RemoteDisk;
use ReflectionProperty;

final class ReflectionWrite
{
    public function remount(RelabelledWrite $object): void
    {
        (new ReflectionProperty(RelabelledWrite::class, 'volume'))->setValue($object, new RemoteDisk());
    }
}
