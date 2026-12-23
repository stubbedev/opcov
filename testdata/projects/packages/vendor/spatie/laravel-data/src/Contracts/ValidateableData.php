<?php

namespace Spatie\LaravelData\Contracts;

use Illuminate\Validation\Validator;

interface ValidateableData
{
    public static function validate(array $payload): array;

    public static function validateAndCreate(array $payload): static;

    public static function withValidator(Validator $validator): void;
}
