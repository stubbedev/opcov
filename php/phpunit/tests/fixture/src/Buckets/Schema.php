<?php

declare(strict_types=1);

namespace Fixture\Buckets;

final class Schema
{
    /** @var array<string, list<Arg>> */
    private static array $defs = [];

    /**
     * @return list<Arg>
     */
    public static function argsOf(Kind $kind): array
    {
        return self::$defs[$kind->value] ??= self::define($kind);
    }

    /**
     * @return list<Arg>
     */
    private static function define(Kind $kind): array
    {
        $args = [];

        foreach (match ($kind) {
            Kind::Point => ['x'],
            Kind::Range => ['from', 'to'],
        } as $name) {
            $args[] = new Arg($name);
        }

        return $args;
    }
}
