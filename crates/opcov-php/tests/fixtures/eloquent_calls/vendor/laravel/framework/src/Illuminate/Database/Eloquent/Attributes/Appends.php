<?php

namespace Illuminate\Database\Eloquent\Attributes;

#[\Attribute]
class Appends
{
    public function __construct(array|string ...$columns)
    {
    }
}
