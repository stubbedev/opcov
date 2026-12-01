<?php

namespace Illuminate\Database\Eloquent\Factories;

/**
 * @template TFactory of \Illuminate\Database\Eloquent\Factories\Factory
 */
trait HasFactory
{
    /** @return TFactory */
    public static function factory($count = null, $state = [])
    {
        return static::newFactory();
    }

    /** @return TFactory|null */
    protected static function newFactory()
    {
        return null;
    }
}
