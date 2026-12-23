<?php

namespace App;

final class Branches
{
    public function instance(CleanType $type): string
    {
        if ($type instanceof CleanType) {
            return 'typed';
        }

        return 'untyped';
    }

    public function missing(CleanType $type, bool $flag): string
    {
        if ($flag) {
            return 'flagged';
        } elseif ($type === null) {
            return 'none';
        }

        return 'some';
    }

    public function open(bool $flag): string
    {
        if ($flag) {
            return 'on';
        }

        return 'off';
    }

    public function chained(CleanType $type, bool $flag, bool $other): bool
    {
        if ($type instanceof CleanType && $flag && $other) {
            return true;
        }

        return $type === null || $flag;
    }

    public function ternary(CleanType $type, ?CleanType $maybe): string
    {
        $picked = $maybe ?: CleanType::ADMIN;
        $kept = $type ?: CleanType::ADMIN;

        return $type instanceof CleanType ? $picked->value : $kept->value;
    }

    public function coalesced(CleanType $type, ?CleanType $maybe, array $map): CleanType
    {
        $first = $type ?? CleanType::ADMIN;
        $second = $maybe ?? $first;

        return $map['key'] ?? $second;
    }

    /**
     * @param array<string, int> $map
     */
    public function offsets(array $map): int
    {
        return $map['key'] ?? 0;
    }

    public function counted(): int
    {
        static $count = 0;

        return $count ??= 1;
    }

    public function nullsafe(CleanType $type, ?CleanType $maybe): string
    {
        return $type?->value . $maybe?->value;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function lookedUp(array $map, string $key): string
    {
        if ($map[$key]) {
            return 'found';
        }

        return 'missing';
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function coalescedLookup(array $map, string $key): CleanType
    {
        return $map[$key] ?? CleanType::ADMIN;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function copiedLookup(array $map, string $key): CleanType
    {
        $found = $map[$key];

        return $found ?? CleanType::ADMIN;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function matchedLookup(array $map, string $key): int
    {
        return match ($map[$key]) {
            CleanType::ADMIN => 1,
            CleanType::NORMAL => 2,
            CleanType::SHARED => 3,
        };
    }

    public function shapedIf(CleanType $type): string
    {
        $shape = ['key' => $type];
        if ($shape['key']) {
            return 'found';
        }

        return 'missing';
    }

    public function shapedCoalesce(CleanType $type): CleanType
    {
        $shape = ['key' => $type];

        return $shape['key'] ?? CleanType::ADMIN;
    }

    /**
     * @param array{key: CleanType} $shape
     */
    public function documentedShape(array $shape): CleanType
    {
        return $shape['key'] ?? CleanType::ADMIN;
    }

    /**
     * @param array{key?: CleanType} $shape
     */
    public function optionalCoalesce(array $shape): CleanType
    {
        return $shape['key'] ?? CleanType::ADMIN;
    }
}
