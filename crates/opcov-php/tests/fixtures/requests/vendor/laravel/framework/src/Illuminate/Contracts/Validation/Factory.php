<?php

namespace Illuminate\Contracts\Validation;

interface Factory
{
    public function make(array $data, array $rules, array $messages = [], array $attributes = []);

    public function extend($rule, $extension, $message = null);
}
