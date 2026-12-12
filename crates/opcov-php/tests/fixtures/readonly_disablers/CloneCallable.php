<?php

namespace App\Disablers;

final class CloneCallable
{
    public function copy(object $object): object
    {
        $copy = clone(...);

        return $copy($object);
    }
}
