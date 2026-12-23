<?php

declare(strict_types=1);

function either(bool $first): string
{
    if ($first) {
        return 'first';
    } else {
        return 'second';
    }
}

function only_then(bool $then): int
{
    $seen = 0;
    if ($then) {
        $seen = 1;
    }
    return $seen;
}

function picked(int $value): string
{
    return match ($value) {
        0 => 'none',
        1, 2 => 'few',
        default => 'many',
    };
}

function delegated(bool $delegate): Generator
{
    if ($delegate) {
        yield from [1, 2, 3];
    } else {
        yield 0;
    }
}

function fails(bool $fail): string
{
    try {
        if ($fail) {
            throw new LogicException('expected');
        } else {
            return 'returned';
        }
    } catch (LogicException) {
        return 'caught';
    }
}

function each_of(iterable $values): int
{
    $sum = 0;
    foreach ($values as $value) {
        if ($value === 1) {
            $sum += 1;
        } else {
            $sum += 2;
        }
    }
    return $sum;
}

function counting(int $limit): int
{
    $sum = 0;
    for ($i = 0; $i < $limit; $i++) {
        $sum += $i;
    }
    return $sum;
}

function nested(int $outer, int $inner): int
{
    $sum = 0;
    while ($outer-- > 0) {
        for ($i = 0; $i < $inner; $i++) {
            $sum++;
        }
        $inner--;
    }
    return $sum;
}

function repeated(int $times): int
{
    $runs = 0;
    do {
        $runs++;
    } while (--$times > 0);
    return $runs;
}

function descending(int $depth, int $width): int
{
    $sum = 0;
    for ($i = 0; $i < $width; $i++) {
        $sum += $depth === 0 ? 1 : descending($depth - 1, $i);
    }
    return $sum;
}
