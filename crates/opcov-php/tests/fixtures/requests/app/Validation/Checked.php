<?php

namespace App\Validation;

use Illuminate\Contracts\Validation\ValidatesWhenResolved;

class Checked implements ValidatesWhenResolved
{
    public function validateResolved()
    {
    }
}
