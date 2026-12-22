<?php

namespace App\Overlaid;

trait Defaults
{
    private static function rows(): array
    {
        return [1];
    }

    private function items(): array
    {
        return [1];
    }

    private static function ready(): true
    {
        return true;
    }

    private function open(): true
    {
        return true;
    }

    public function looped(): void
    {
        foreach (self::rows() as $selfRow) {
        }
        foreach (static::rows() as $staticRow) {
        }
        foreach ($this->items() as $itemRow) {
        }
    }

    public function flagged(): int
    {
        if (self::ready()) {
            return 1;
        }
        if (static::ready()) {
            return 2;
        }
        if ($this->open()) {
            return 3;
        }
        return 0;
    }
}

final class Defaulting
{
    use Defaults;
}

final class Overriding
{
    use Defaults;

    private static function rows(): array
    {
        return [];
    }

    private function items(): array
    {
        return [];
    }

    private static function ready(): false
    {
        return false;
    }

    private function open(): false
    {
        return false;
    }
}
