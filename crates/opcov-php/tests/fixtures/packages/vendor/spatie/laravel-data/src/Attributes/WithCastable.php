<?php

namespace Spatie\LaravelData\Attributes;

use Attribute;

#[Attribute(Attribute::TARGET_CLASS | Attribute::TARGET_PROPERTY)]
class WithCastable
{
    public function __construct(
        public string $castableClass,
        mixed ...$arguments
    ) {
    }
}
