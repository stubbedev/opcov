<?php

namespace App\Disablers;

use App\Clones\RelabelledWrite;
use App\Clones\RemoteDisk;
use ReflectionProperty;

final class RuntimeReflection
{
    public function remount(RelabelledWrite $object, string $suffix): void
    {
        $property = new ReflectionProperty(RelabelledWrite::class, 'volume');
        $property->{'set' . $suffix}($object, new RemoteDisk());
    }
}
