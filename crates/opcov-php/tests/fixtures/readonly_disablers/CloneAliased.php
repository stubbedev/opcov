<?php

namespace App\Disablers;

use function \clone as copy;

final class CloneAliased
{
    /**
     * @param array<string, mixed> $properties
     */
    public function copy(object $object, array $properties): object
    {
        return copy($object, $properties);
    }
}
