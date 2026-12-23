<?php

namespace App\Disablers;

final class CloneDynamic
{
    /**
     * @param array<string, mixed> $properties
     */
    public function copy(object $object, array $properties): object
    {
        return clone($object, $properties);
    }
}
