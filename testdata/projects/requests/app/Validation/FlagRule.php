<?php

namespace App\Validation;

class FlagRule
{
    public function present($attribute, $value): bool
    {
        return true;
    }
}
