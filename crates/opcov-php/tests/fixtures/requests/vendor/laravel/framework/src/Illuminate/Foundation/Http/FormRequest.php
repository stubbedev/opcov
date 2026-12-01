<?php

namespace Illuminate\Foundation\Http;

use Illuminate\Contracts\Validation\ValidatesWhenResolved;
use Illuminate\Http\Request;
use Illuminate\Validation\ValidatesWhenResolvedTrait;

class FormRequest extends Request implements ValidatesWhenResolved
{
    use ValidatesWhenResolvedTrait;

    protected function getValidatorInstance()
    {
        return null;
    }

    public function validationData()
    {
        return $this->all();
    }

    protected function validationRules()
    {
        return [];
    }

    public function messages()
    {
        return [];
    }

    public function attributes()
    {
        return [];
    }
}
