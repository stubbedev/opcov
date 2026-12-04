<?php

namespace Illuminate\Support\Facades;

/**
 * @method static bool allows($ability, $arguments = [])
 */
class Gate
{
    public static function allows($ability, $arguments = [])
    {
        return true;
    }
}
