<?php

namespace App\Disablers;

use function \clone as copy;

final class CloneAliasedCallable
{
    public function copy(object $object): object
    {
        $copy = copy(...);

        return $copy($object);
    }
}
