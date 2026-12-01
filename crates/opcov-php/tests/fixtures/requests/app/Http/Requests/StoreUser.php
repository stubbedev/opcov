<?php

namespace App\Http\Requests;

use App\Rules\Legacy;
use App\Rules\Uppercase;
use Illuminate\Foundation\Http\FormRequest;

class StoreUser extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return ['name' => [new Uppercase(), new Legacy()], 'nick' => 'required|uppercase_name:3'];
    }

    protected function prepareForValidation(): void
    {
    }

    public function messages(): array
    {
        return [];
    }

    private function withValidator($validator): void
    {
    }

    public function normalize(): string
    {
        return '';
    }
}
