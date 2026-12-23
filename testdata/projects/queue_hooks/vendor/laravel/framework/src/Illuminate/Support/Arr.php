<?php

namespace Illuminate\Support;

class Arr
{
    public static function wrap($value): array
    {
        return is_array($value) ? $value : [$value];
    }
}
