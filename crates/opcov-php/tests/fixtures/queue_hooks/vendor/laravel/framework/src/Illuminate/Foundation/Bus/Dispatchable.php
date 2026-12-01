<?php

namespace Illuminate\Foundation\Bus;

trait Dispatchable
{
    /**
     * @return \Illuminate\Foundation\Bus\PendingDispatch
     */
    public static function dispatch(...$arguments)
    {
        return new PendingDispatch(new static(...$arguments));
    }
}
