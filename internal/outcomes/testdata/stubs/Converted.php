<?php

namespace App\Overlaid;

final class Converted
{
    private static function largest(): int
    {
        return PHP_INT_MAX;
    }

    private static function smallest(): int
    {
        return PHP_INT_MIN;
    }

    /** @return positive-int */
    private static function positive(): int
    {
        return 2;
    }

    private static function digits(): string
    {
        return '12';
    }

    /** @return array<'a', int> */
    private static function claimedKeys(): array
    {
        return ['b' => 1];
    }

    /** @return array<string, int> */
    private static function documentedKeys(): array
    {
        return ['12' => 1];
    }

    public static function added(): int
    {
        $sum = self::largest() + 1;
        if (is_int($sum)) {
            return 1;
        }
        return 0;
    }

    public static function subtracted(): int
    {
        $difference = self::smallest() - 1;
        if (is_int($difference)) {
            return 1;
        }
        return 0;
    }

    public static function multiplied(): int
    {
        $product = self::largest() * 2;
        if (is_int($product)) {
            return 1;
        }
        return 0;
    }

    public static function negated(): int
    {
        $negated = -self::smallest();
        if (is_int($negated)) {
            return 1;
        }
        return 0;
    }

    public static function divided(): int
    {
        $quotient = self::smallest() / -1;
        if (is_int($quotient)) {
            return 1;
        }
        return 0;
    }

    public static function incremented(): int
    {
        $next = self::largest();
        $next++;
        if (is_int($next)) {
            return 1;
        }
        return 0;
    }

    public static function decremented(): int
    {
        $previous = self::smallest();
        --$previous;
        if (is_int($previous)) {
            return 1;
        }
        return 0;
    }

    public static function compounded(): int
    {
        $compound = self::largest();
        $compound += 1;
        if (is_int($compound)) {
            return 1;
        }
        return 0;
    }

    public static function stepped(): int
    {
        $list = [self::largest()];
        $list[0]++;
        if (is_int($list[0])) {
            return 1;
        }
        return 0;
    }

    public static function totalled(): int
    {
        $total = array_sum([self::largest(), 1]);
        if (is_int($total)) {
            return 1;
        }
        return 0;
    }

    public static function absolute(): int
    {
        $absolute = abs(self::smallest());
        if (is_int($absolute)) {
            return 1;
        }
        return 0;
    }

    public static function compared(): int
    {
        $raised = self::largest() + 1;
        if ($raised === (float) $raised) {
            return 1;
        }
        return 0;
    }

    public static function cast(): int
    {
        $cast = (int) (self::positive() * PHP_INT_MAX * 2);
        if ($cast) {
            return 1;
        }
        return 0;
    }

    public static function textual(): int
    {
        $digit = '9';
        $digit++;
        if (is_string($digit)) {
            return 1;
        }
        return 0;
    }

    public static function keyed(): int
    {
        foreach ([self::digits() => 1] as $key => $value) {
            if (is_string($key)) {
                return 1;
            }
        }
        return 0;
    }

    public static function written(): int
    {
        $entries = [];
        $entries[self::digits()] = 1;
        foreach ($entries as $entry => $value) {
            if (is_string($entry)) {
                return 1;
            }
        }
        return 0;
    }

    public static function first(): int
    {
        $first = array_key_first([self::digits() => 1]);
        if (is_string($first)) {
            return 1;
        }
        return 0;
    }

    public static function documented(): int
    {
        foreach (self::documentedKeys() as $documented => $value) {
            if (is_string($documented)) {
                return 1;
            }
        }
        return 0;
    }

    public static function held(): int
    {
        $held = [];
        foreach ([self::digits() => 1] as $digit => $value) {
            $held[] = $digit;
        }
        foreach ($held as $holding) {
            if (is_string($holding)) {
                return 1;
            }
        }
        return 0;
    }

    public static function filtered(): int
    {
        $kept = array_filter([self::digits() => 1], static function ($filtered): bool {
            if (is_string($filtered)) {
                return true;
            }
            return false;
        }, ARRAY_FILTER_USE_KEY);
        if ($kept === [3]) {
            return 1;
        }
        return 0;
    }

    public static function bounded(): int
    {
        $bounded = random_int(1, 10) + 2;
        if (is_int($bounded)) {
            return 1;
        }
        return 0;
    }

    public static function truthy(): int
    {
        $counted = count([self::digits()]) + 1;
        if ($counted) {
            return 1;
        }
        return 0;
    }

    public static function listed(): int
    {
        foreach ([4, 5] as $index => $value) {
            if (is_int($index)) {
                return 1;
            }
        }
        return 0;
    }

    public static function named(): int
    {
        foreach (['a' => 1, 'b' => 2] as $name => $value) {
            if (is_string($name)) {
                return 1;
            }
        }
        return 0;
    }

    public static function spelled(): int
    {
        foreach ([self::digits() => 1] as $spelled => $value) {
            if (is_string((string) $spelled)) {
                return 1;
            }
        }
        return 0;
    }

    public static function joined(): int
    {
        foreach ([self::digits() => 1] as $joined => $value) {
            if (is_string($joined . 'x')) {
                return 1;
            }
        }
        return 0;
    }

    public static function claimed(): int
    {
        foreach (self::claimedKeys() as $claimed => $value) {
            if ($claimed === 'a') {
                return 1;
            }
        }
        return 0;
    }

    public static function measured(): int
    {
        $length = strlen(self::digits()) + 1;
        if ($length) {
            return 1;
        }
        return 0;
    }

    public static function sorted(): int
    {
        $digits = [Digit::One, Digit::Two];
        usort($digits, static function ($left, $right): int {
            if (is_string($left->name)) {
                return 1;
            }
            return 0;
        });
        if (count($digits) > 5) {
            return 1;
        }
        return 0;
    }

    public static function ranged(): int
    {
        $from = strlen(self::digits());
        foreach (array_map(static fn (int $step): int => $step, range($from, $from + 2)) as $ranged) {
            return 1;
        }
        if ($from > 5) {
            return 1;
        }
        return 0;
    }
}

enum Digit
{
    case One;
    case Two;
}
