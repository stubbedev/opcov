<?php

namespace Illuminate\Database\Eloquent\Attributes;

#[\Attribute]
class Touches
{
    public function __construct(array|string ...$relations)
    {
    }
}
