<?php

namespace Illuminate\Container\Attributes;

use Attribute;
use UnitEnum;

#[Attribute(Attribute::TARGET_CLASS | Attribute::IS_REPEATABLE)]
class Bind
{
    /**
     * @var class-string
     */
    public string $concrete;

    /**
     * @var non-empty-array<int, non-empty-string>
     */
    public array $environments = [];

    /**
     * @param  class-string  $concrete
     * @param  non-empty-array<int, \BackedEnum|non-empty-string>|non-empty-string|\UnitEnum  $environments
     */
    public function __construct(
        string $concrete,
        string|array|UnitEnum $environments = ['*'],
    ) {
        $this->concrete = $concrete;
    }
}
