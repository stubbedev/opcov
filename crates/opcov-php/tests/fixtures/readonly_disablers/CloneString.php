<?php

namespace App\Disablers;

final class CloneString
{
    public function copy(object $object): object
    {
        $copy = 'clone';

        return $copy($object);
    }
}
