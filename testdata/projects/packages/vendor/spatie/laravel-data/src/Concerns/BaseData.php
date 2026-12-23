<?php

namespace Spatie\LaravelData\Concerns;

use Spatie\LaravelData\DataPipeline;
use Spatie\LaravelData\Support\Creation\CreationContext;
use Spatie\LaravelData\Support\Creation\CreationContextFactory;

trait BaseData
{
    public static function optional(mixed ...$payloads): ?static
    {
        return static::from(...$payloads);
    }

    public static function from(mixed ...$payloads): static
    {
        return static::factory()->from(...$payloads);
    }

    public static function collect(mixed $items, ?string $into = null): array
    {
        return static::factory()->collect($items, $into);
    }

    public static function factory(?CreationContext $creationContext = null): CreationContextFactory
    {
        return CreationContextFactory::createFromConfig(static::class);
    }

    public static function normalizers(): array
    {
        return [];
    }

    public static function pipeline(): DataPipeline
    {
        return DataPipeline::create()->into(static::class);
    }

    public static function prepareForPipeline(array $properties): array
    {
        return $properties;
    }
}
