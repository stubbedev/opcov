<?php

namespace App\Disablers;

final class RuntimeClone
{
    public function copy(object $object): object
    {
        $copy = 'clo' . 'ne';

        return $copy($object);
    }
}
