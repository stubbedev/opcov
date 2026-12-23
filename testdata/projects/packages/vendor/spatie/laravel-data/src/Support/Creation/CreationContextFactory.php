<?php

namespace Spatie\LaravelData\Support\Creation;

class CreationContextFactory
{
    public function __construct(public string $dataClass)
    {
    }

    public static function createFromConfig(string $dataClass): self
    {
        return new self($dataClass);
    }

    public function alwaysValidate(): self
    {
        return $this;
    }

    public function from(mixed ...$payloads)
    {
        return null;
    }

    public function collect(mixed $items, ?string $into = null): array
    {
        return [];
    }
}
