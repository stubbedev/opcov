<?php

namespace App\Validation;

class DependentRule
{
    public function validate($attribute, $value): bool
    {
        return true;
    }
}
