<?php
function both(bool $a, bool $b): string
{
    $out = $a ? 'a' : '-';
    return $out . ($b ? 'b' : '-');
}

function each(array $items): int
{
    $sum = 0;
    foreach ($items as $item) {
        if ($item > 10) {
            break;
        }
        $sum += $item;
    }
    return $sum;
}

function fact(int $n): int
{
    if ($n < 2) {
        return 1;
    }
    return $n * fact($n - 1);
}

function gen(int $n): Generator
{
    while ($n > 0) {
        $got = yield $n--;
        if ($got) {
            return 'stopped';
        }
    }
    return 'done';
}

function risky(bool $throw, bool $early): string
{
    try {
        if ($early) {
            return 'early';
        }
        fails($throw);
    } catch (LogicException $e) {
        return $throw ? 'caught' : 'never';
    } finally {
        $x = $early ? 1 : 2;
    }
    return 'end';
}

function fails(bool $throw): void
{
    if ($throw) {
        throw new LogicException('x');
    }
}

function unwinds(bool $throw): string
{
    $kind = $throw ? 'bad' : 'good';
    fails($throw);
    return $throw ? 'never' : $kind;
}

function around(): string
{
    do {
        $n = ($n ?? 0) + 1;
    } while ($n < 4);
    return "n$n";
}

function lazy(bool $a): string
{
    static $cache = strtolower('X');
    return $a ? $cache : 'none';
}

function same(mixed $a): string
{
    if ($a == new ArrayObject([1])) {
        return 'eq';
    }
    return 'ne';
}
