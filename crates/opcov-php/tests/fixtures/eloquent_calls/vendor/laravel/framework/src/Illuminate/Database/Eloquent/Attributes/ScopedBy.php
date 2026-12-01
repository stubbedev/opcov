<?php

namespace Illuminate\Database\Eloquent\Attributes;

#[\Attribute]
class ScopedBy
{
    public function __construct(public array|string $classes)
    {
    }
}
