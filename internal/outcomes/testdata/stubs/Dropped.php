<?php

namespace App\Overlaid;

final class Dropped
{
    private static bool $gone = false;

    public ?int $size = null;

    /** @return never */
    private static function gone()
    {
        self::$gone = true;
    }

    /** @param list<int> $rows */
    private static function drain(array &$rows): void
    {
        $rows = [];
    }

    private static function size(): int
    {
        return 1;
    }

    /** @phpstan-assert string $value */
    private static function text(mixed $value): void
    {
    }

    /** @phpstan-assert-if-true string $value */
    private static function isText(mixed $value): bool
    {
        return true;
    }

    /** @param string $id */
    public static function assigned($id): int
    {
        $found = 0;
        if ($id === 1) {
            $found = 1;
        }
        if ($found) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function counted($id): int
    {
        $count = 0;
        if ($id === 1) {
            $count++;
        }
        if ($count) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function nulled($id): int
    {
        $name = 'a';
        if ($id === null) {
            $name = null;
        }
        if ($name === null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function kept($id): int
    {
        $kept = 0;
        if (is_string($id)) {
            $kept = 1;
        }
        if ($kept) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function otherwise($id): int
    {
        $chosen = 0;
        if ($id !== 1) {
            $chosen = 1;
        } elseif ($chosen > 5) {
            $chosen = 2;
        }
        if ($chosen) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function whiled($id): int
    {
        $passes = 0;
        while (!is_string($id)) {
            $passes = 1;
            break;
        }
        if ($passes) {
            return 1;
        }
        return 0;
    }

    /** @param 'a'|'b' $id */
    public static function switched($id): int
    {
        $arm = null;
        switch ($id) {
            case 'a':
                $arm = 1;
                break;
            case 'b':
                $arm = 2;
                break;
        }
        if ($arm === null) {
            return 1;
        }
        return 0;
    }

    /** @param non-empty-list<int> $ids */
    public static function iterated($ids): int
    {
        $last = 0;
        foreach ($ids as $each) {
            $last = 1;
        }
        if ($last) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function repeated($id): int
    {
        $seen = 0;
        foreach ([1, 2] as $pass) {
            if ($seen) {
                return 1;
            }
            if ($id === 1) {
                $seen = 1;
            }
        }
        return 0;
    }

    /** @param string $id */
    public static function left($id, ?string $left): int
    {
        if (is_string($id)) {
            if ($left === null) {
                return 0;
            }
        }
        if ($left === null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function either($id, ?string $either): int
    {
        if ($id === null || $either === null) {
            if ($either === null) {
                return 1;
            }
        }
        return 0;
    }

    public static function went(?string $went): int
    {
        if ($went === null) {
            self::gone();
        }
        if ($went === null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function equal(mixed $equal, $id): int
    {
        if ($equal === $id) {
            if (is_string($equal)) {
                return 1;
            }
        }
        return 0;
    }

    /** @param list<string> $ids */
    public static function listed(mixed $listed, array $ids): int
    {
        if (in_array($listed, $ids, true)) {
            if (is_string($listed)) {
                return 1;
            }
        }
        return 0;
    }

    /** @param string $id */
    public static function both(mixed $both, $id): int
    {
        if ($both === $id && is_string($both)) {
            return 1;
        }
        $twin = $both === $id ? $both : null;
        return 0;
    }

    /** @param string $id */
    public static function chosen(mixed $picked, $id): int
    {
        return $picked === $id ? (is_string($picked) ? 1 : 2) : 3;
    }

    public static function asserted(mixed $asserted): int
    {
        self::text($asserted);
        if (is_string($asserted)) {
            return 1;
        }
        return 0;
    }

    public static function confirmed(mixed $confirmed): int
    {
        if (self::isText($confirmed)) {
            if (is_string($confirmed)) {
                return 1;
            }
        }
        return 0;
    }

    /** @param string $id */
    public static function captured($id): int
    {
        $capture = 0;
        if ($id === 1) {
            $capture = 1;
        }
        $read = static function () use ($capture): int {
            if ($capture) {
                return 1;
            }
            return 0;
        };
        if ($read() === 1) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function emptied($id): int
    {
        $emptieds = [1];
        if ($id === 1) {
            $emptieds = [];
        }
        foreach ($emptieds as $emptied) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function guarded($id, ?string $guarded): int
    {
        if ($id === null || $guarded === null) {
            return 0;
        }
        if ($guarded !== null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function inside($id): int
    {
        if ($id !== null) {
            $inside = 1;
            if ($inside) {
                return 1;
            }
        }
        return 0;
    }

    /** @param string $id */
    public static function unrelated($id): int
    {
        $unrelated = 1;
        if ($id !== null) {
            $other = 2;
        }
        missing_function();
        if ($unrelated) {
            return 1;
        }
        return 0;
    }

    /** @param non-empty-list<int> $ids */
    public static function tested($ids): int
    {
        $testeds = [];
        foreach ($ids as $each) {
            $testeds[] = $each;
        }
        if (empty($testeds)) {
            return 0;
        }
        foreach ($testeds as $tested) {
            return 1;
        }
        return 0;
    }

    /** @param non-empty-list<int> $ids */
    public static function untested($ids): int
    {
        $untesteds = [];
        foreach ($ids as $each) {
            if ($each) {
                $untesteds = [$each];
            }
        }
        if (empty($untesteds)) {
            return 0;
        }
        if (count($ids) > 1) {
            $untesteds = array_filter($untesteds, static fn (int $kept): bool => $kept > 5);
        }
        foreach ($untesteds as $untested) {
            return 1;
        }
        return 0;
    }

    /** @param non-empty-list<int> $ids */
    public static function taken($ids): int
    {
        $takens = [];
        foreach ($ids as $each) {
            $takens = [$each];
        }
        if (empty($takens)) {
            return 0;
        }
        array_pop($takens);
        foreach ($takens as $taken) {
            return 1;
        }
        return 0;
    }

    /** @param non-empty-list<int> $ids */
    public static function added($ids): int
    {
        $addeds = [];
        foreach ($ids as $each) {
            $addeds = [$each];
        }
        $addeds[] = 1;
        $list = static function () use ($addeds): void {
            foreach ($addeds as $added) {
            }
        };
        $list();
        return 0;
    }

    /** @param non-empty-list<int> $ids */
    public static function unset($ids): int
    {
        $unsets = ['a' => 0];
        foreach ($ids as $each) {
            $unsets = ['a' => $each];
        }
        if (!empty($unsets)) {
            unset($unsets['a']);
        }
        foreach ($unsets as $unset) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function conjoined(?string $conjoined, $id): int
    {
        if ($id !== null && $conjoined === null) {
            return 0;
        }
        if ($conjoined === null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function member(?self $member, $id): int
    {
        if ($member === null) {
            return 0;
        }
        if ($member->size === $id) {
            return 2;
        }
        if ($member !== null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function declared(string $declared, $id): int
    {
        if ($declared === $id) {
            return 2;
        }
        if ($declared !== null) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function popped($id): int
    {
        $poppeds = [self::size()];
        if (empty($poppeds)) {
            return 0;
        }
        if ($id === 1) {
            array_pop($poppeds);
        }
        foreach ($poppeds as $popped) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function cleared($id): int
    {
        $cleareds = [self::size()];
        if (empty($cleareds)) {
            return 0;
        }
        if ($id === 1) {
            unset($cleareds[0]);
        }
        foreach ($cleareds as $cleared) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function replaced($id): int
    {
        $replaceds = [self::size()];
        if (empty($replaceds)) {
            return 0;
        }
        if ($id === 1) {
            $replaceds = [];
        }
        foreach ($replaceds as $replaced) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function drained($id): int
    {
        $draineds = [self::size()];
        if (empty($draineds)) {
            return 0;
        }
        if ($id === 1) {
            self::drain($draineds);
        }
        foreach ($draineds as $drained) {
            return 1;
        }
        return 0;
    }

    /** @param string $id */
    public static function worded($id): int
    {
        $wordeds = [1];
        if ($id === 1) {
            $wordeds = 'text';
        }
        if (empty($wordeds)) {
            return 0;
        }
        foreach ($wordeds as $worded) {
            return 1;
        }
        return 0;
    }
}
