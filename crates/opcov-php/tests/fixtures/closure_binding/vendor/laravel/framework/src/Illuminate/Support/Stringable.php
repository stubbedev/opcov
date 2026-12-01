<?php

namespace Illuminate\Support;

use Illuminate\Support\Traits\Macroable;

class Stringable
{
    use Macroable;

    public function __construct(protected string $value = '')
    {
    }
}
