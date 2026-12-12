<?php

declare(strict_types=1);

namespace Fixture\Buckets;

final class Registry
{
    private static ?string $booted = null;

    private static int $classes = 0;

    public static function boot(string $by): void
    {
        self::$booted ??= $by;
    }

    public static function bootedBy(): ?string
    {
        return self::$booted;
    }

    public static function openClass(): int
    {
        return ++self::$classes;
    }

    public static function closeClass(): int
    {
        return --self::$classes;
    }
}
