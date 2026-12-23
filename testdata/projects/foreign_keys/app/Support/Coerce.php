<?php

namespace App\Support;

final class Coerce
{
    public static function toInt(mixed $value, int $default = 0): int
    {
        return is_numeric($value) ? (int) $value : $default;
    }

    /**
     * @return list<int>
     */
    public static function toIntList(mixed $value): array
    {
        return array_values(array_map(static fn (mixed $item): int => self::toInt($item), (array) $value));
    }

    /**
     * @param  list<int>  $ids
     * @return list<int>
     */
    public static function firstHalf(array $ids): array
    {
        return array_slice($ids, 0, intdiv(count($ids), 2));
    }
}
