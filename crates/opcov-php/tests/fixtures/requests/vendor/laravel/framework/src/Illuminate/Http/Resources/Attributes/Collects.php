<?php

namespace Illuminate\Http\Resources\Attributes;

use Attribute;

#[Attribute(Attribute::TARGET_CLASS)]
class Collects
{
    public function __construct(public string $class)
    {
    }
}
