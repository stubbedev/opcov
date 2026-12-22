<?php

use function extract as unpackInto;

function unionOfEdges(bool $a, bool $b): string
{
    $out = $a ? 'a' : '-';
    return $out . ($b ? 'b' : '-');
}

function sameCondition(?string $s): int
{
    $n = $s === null ? 1 : 2;
    return is_string($s) ? $n : -$n;
}

function impliedByShortCircuit(bool $a, bool $b): int
{
    if ($a && $b) {
        return 1;
    }
    return $a ? 2 : 3;
}

function rewritten(bool $a): int
{
    $n = $a ? 1 : 2;
    $a = !$a;
    return $a ? $n : -$n;
}

function referenced(bool $a): int
{
    $n = $a ? 1 : 2;
    flips($a);
    return $a ? $n : -$n;
}

function flips(bool &$a): void
{
    $a = !$a;
}

function writtenInALoop(bool $a): int
{
    $n = 0;
    foreach ([1] as $_) {
        $n += $a ? 1 : 2;
        $a = !$a;
    }
    return $a ? $n : -$n;
}

function literals(int $k): int
{
    $n = match ($k) {
        1, 2 => 10,
        3 => 20,
        default => 30,
    };
    return $k === 3 ? $n : -$n;
}

function repeatedLiteral(int $k): int
{
    $n = match ($k) {
        1 => 10,
        1 => 20,
        default => 30,
    };
    return $k === 1 ? $n : -$n;
}

function foldedLiteral(int $k): int
{
    $n = match ($k) {
        1 => 10,
        0 + 1 => 20,
        2 => 30,
        default => 40,
    };
    return $k === 2 ? $n : -$n;
}

function extracts(bool $a): int
{
    $n = $a ? 1 : 2;
    unpackInto(['a' => !$a]);
    return $a ? $n : -$n;
}

function mutableObject(ArrayObject $o): int
{
    $n = $o ? 1 : 2;
    $o->append(1);
    return $o ? $n : -$n;
}

function truthyAndNull(mixed $v): int
{
    $n = $v ? 1 : 2;
    return $v === null ? $n : -$n;
}

function parameters(int|string $v): int
{
    $n = is_int($v) ? 1 : 2;
    return is_string($v) ? $n : -$n;
}

function instance(object $o): int
{
    $n = $o instanceof Countable ? 1 : 2;
    return $o instanceof Countable ? $n : -$n;
}

function repeatedCall(): int
{
    $n = alternates() ? 1 : 2;
    return alternates() ? $n : -$n;
}

function alternates(): bool
{
    static $last = false;
    return $last = !$last;
}

function exercise(): void
{
    unionOfEdges(true, true);
    unionOfEdges(false, false);
    sameCondition(null);
    sameCondition('a');
    impliedByShortCircuit(true, true);
    rewritten(true);
    rewritten(false);
    referenced(true);
    referenced(false);
    writtenInALoop(true);
    writtenInALoop(false);
    literals(1);
    literals(3);
    literals(4);
    repeatedLiteral(1);
    repeatedLiteral(2);
    foldedLiteral(1);
    foldedLiteral(2);
    foldedLiteral(3);
    extracts(true);
    extracts(false);
    mutableObject(new ArrayObject());
    truthyAndNull(1);
    truthyAndNull(null);
    truthyAndNull(0);
    parameters(1);
    parameters('a');
    instance(new ArrayObject());
    instance(new stdClass());
    repeatedCall();
}
