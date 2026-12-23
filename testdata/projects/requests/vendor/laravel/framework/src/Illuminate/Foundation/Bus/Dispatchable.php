<?php

namespace Illuminate\Foundation\Bus;

trait Dispatchable
{
    public static function dispatch(...$arguments)
    {
        return new static(...$arguments);
    }
}
