<?php

namespace Spatie\LaravelData\Attributes;

use Attribute;

#[Attribute(Attribute::TARGET_CLASS | Attribute::TARGET_PROPERTY)]
class WithCast
{
    public function __construct(
        public string $castClass,
        mixed ...$arguments
    ) {
    }
}
