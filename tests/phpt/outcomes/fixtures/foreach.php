<?php

declare(strict_types=1);

final class Fragile
{
    public function __construct(private bool $throws)
    {
    }

    public function __destruct()
    {
        if ($this->throws) {
            throw new LogicException('released');
        }
    }
}

final class Reentrant
{
    public function __destruct()
    {
        walk([1]);
    }
}

function walk(iterable $values): int
{
    $count = 0;
    foreach ($values as $value) {
        $count++;
    }
    return $count;
}

function release(Closure $make, int $count): int
{
    $seen = 0;
    foreach (range(1, $count) as $item) {
        $seen++;
        $item = $make($item);
    }
    return $seen;
}

function find(array $values, mixed $wanted): ?int
{
    foreach ($values as $position => $value) {
        if ($value === $wanted) {
            break;
        }
    }
    return $position ?? null;
}

function replace(mixed $current, array $values): mixed
{
    foreach ($values as $current) {
        echo '';
    }
    return $current;
}

function typed(array $values): int
{
    $holder = new class {
        public int $number = 0;
    };
    $number = &$holder->number;
    foreach ($values as $number) {
        echo '';
    }
    return $number;
}

function pairs(array $rows): int
{
    $sum = 0;
    foreach ($rows as [$left, $right]) {
        $sum += $left * $right;
    }
    return $sum;
}
