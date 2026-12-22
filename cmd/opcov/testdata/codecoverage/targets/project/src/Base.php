<?php

namespace App;

abstract class Base
{
    public function base(bool $loud): string
    {
        if ($loud) {
            return 'BASE';
        }

        return 'base';
    }
}
