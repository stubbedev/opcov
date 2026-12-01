<?php

namespace Illuminate\Database\Eloquent\Attributes;

#[\Attribute]
class UseFactory
{
    public function __construct(public string $factoryClass)
    {
    }
}
