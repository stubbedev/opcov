<?php

declare(strict_types=1);

namespace OpCov\PHPUnit\Tests\Integration;

final class Covered
{
    /**
     * @return list<string>
     */
    public static function in(Report $report): array
    {
        return self::walk('', $report->document['files'] ?? null);
    }

    /**
     * @return list<string>
     */
    private static function walk(string $at, mixed $node): array
    {
        if (!is_array($node) || $node === []) {
            return [];
        }

        if (is_int($node[0] ?? null)) {
            return [$at];
        }

        $found = [];

        foreach (array_keys($node) as $key) {
            if ($key === 'span') {
                continue;
            }

            $found = [...$found, ...self::walk(sprintf('%s/%s', $at, $key), $node[$key] ?? null)];
        }

        return $found;
    }
}
