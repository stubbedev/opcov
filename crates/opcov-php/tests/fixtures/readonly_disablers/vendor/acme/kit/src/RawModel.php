<?php

namespace Acme\Kit;

trait RawModel
{
    public function newFromBuilder($attributes = [], $connection = null)
    {
        return (new \ReflectionClass(static::class))->newInstanceWithoutConstructor();
    }
}
