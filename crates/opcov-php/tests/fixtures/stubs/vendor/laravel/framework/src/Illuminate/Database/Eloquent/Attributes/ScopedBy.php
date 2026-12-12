<?php

namespace Illuminate\Database\Eloquent\Attributes;

use Attribute;

#[Attribute(Attribute::TARGET_CLASS)]
class ScopedBy
{
    /**
     * @param  class-string|class-string[]  $classes
     */
    public function __construct(public array|string $classes)
    {
    }
}
