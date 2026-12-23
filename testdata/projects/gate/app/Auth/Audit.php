<?php

namespace App\Auth;

class Audit
{
    public static function inspect($user, string $ability)
    {
        return null;
    }

    public function record($user, string $ability, $result)
    {
        return null;
    }
}
