<?php

namespace Spatie\LaravelData\Attributes;

use Attribute;

#[Attribute(Attribute::TARGET_CLASS | Attribute::TARGET_PROPERTY)]
class WithTransformer
{
    public function __construct(
        public string $transformerClass,
        mixed ...$arguments
    ) {
    }
}
