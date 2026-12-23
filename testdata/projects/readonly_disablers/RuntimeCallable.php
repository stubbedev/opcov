<?php

namespace App\Disablers;

final class RuntimeCallable
{
    public function copy(object $object): object
    {
        return call_user_func('clo' . 'ne', $object);
    }
}
