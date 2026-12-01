<?php

namespace Spatie\LaravelData\Attributes;

use Attribute;

#[Attribute(Attribute::TARGET_CLASS | Attribute::TARGET_PROPERTY)]
class WithCastAndTransformer
{
    public function __construct(
        public string $class,
        mixed ...$arguments
    ) {
    }
}
