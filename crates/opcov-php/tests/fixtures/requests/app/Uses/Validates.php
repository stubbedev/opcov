<?php

namespace App\Uses;

use Illuminate\Contracts\Validation\Factory;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Validator;

class Validates
{
    public function run(Request $request, Factory $factory): void
    {
        $request->validate(['name' => 'required|uppercase_name:3']);
        Validator::make([], ['flag' => ['present_flag']]);
        validator([], ['a' => 'dependentRule']);
        $factory->make([], ['a' => ['nullable', 'Uppercase_Name']]);
        $this->other(['name' => 'uppercase_name']);
        $request->validate(['name' => 'required']);
    }

    public function other(array $rules): void
    {
    }
}
