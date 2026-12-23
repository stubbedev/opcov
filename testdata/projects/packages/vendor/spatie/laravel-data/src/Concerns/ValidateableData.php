<?php

namespace Spatie\LaravelData\Concerns;

use Illuminate\Validation\Validator;

trait ValidateableData
{
    public static function validate(array $payload): array
    {
        return $payload;
    }

    public static function validateAndCreate(array $payload): static
    {
        return static::factory()->alwaysValidate()->from($payload);
    }

    public static function withValidator(Validator $validator): void
    {
    }

    public static function getValidationRules(array $payload): array
    {
        return [];
    }
}
