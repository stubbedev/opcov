<?php

namespace Illuminate\Validation;

trait ValidatesWhenResolvedTrait
{
    public function validateResolved()
    {
        $this->prepareForValidation();
        $this->passedValidation();
    }

    protected function prepareForValidation()
    {
    }

    protected function getValidatorInstance()
    {
        return $this->validator();
    }

    protected function passedValidation()
    {
    }

    protected function failedValidation($validator)
    {
    }

    protected function passesAuthorization()
    {
        return true;
    }

    protected function failedAuthorization()
    {
    }
}
