<?php

namespace Spatie\LaravelData\Contracts;

use Spatie\LaravelData\DataPipeline;
use Spatie\LaravelData\Support\Creation\CreationContext;
use Spatie\LaravelData\Support\Creation\CreationContextFactory;

interface BaseData
{
    public static function optional(mixed ...$payloads): ?static;

    public static function from(mixed ...$payloads): static;

    public static function collect(mixed $items, ?string $into = null): array;

    public static function factory(?CreationContext $creationContext = null): CreationContextFactory;

    public static function normalizers(): array;

    public static function prepareForPipeline(array $properties): array;

    public static function pipeline(): DataPipeline;
}
