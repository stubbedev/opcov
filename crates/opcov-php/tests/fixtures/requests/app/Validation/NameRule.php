<?php

namespace App\Validation;

class NameRule
{
    public function check($attribute, $value): bool
    {
        return true;
    }

    public function replace($message): string
    {
        return $message;
    }

    public function validate($attribute, $value): bool
    {
        return true;
    }
}
