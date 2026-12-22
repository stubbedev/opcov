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

function assignedAnew(bool $a): int
{
    $n = $a ? 1 : 2;
    $a = alternates();
    return $a ? $n : -$n;
}

function assignedInOneBranch(int $k): int
{
    $found = false;
    if ($k === 1) {
        $found = true;
    }
    return $found ? 1 : 2;
}

function assignedInEveryBranch(int $k): string
{
    if ($k === 1) {
        $name = 'one';
    } elseif ($k === 2) {
        if (alternates()) {
            $name = null;
        } else {
            $name = 'two';
        }
    } else {
        $name = null;
    }
    return $name ?? '-';
}

function assignedACondition(int $k): int
{
    $first = $k === 1;
    $n = $first ? 1 : 2;
    return $k === 1 ? $n : -$n;
}

function leftThroughFinally(bool $a, bool $b): int
{
    $v = 1;
    try {
        if ($a) {
            if ($b) {
                return 1;
            }
            $v = null;
        }
    } finally {
        $n = $v ? 1 : 2;
    }
    return $n;
}

function matchesTrue(int $k, ?string $s): int
{
    $n = match (true) {
        $k === 1, $s === null => 1,
        $k === 2 => 2,
        default => 3,
    };
    return $k === 2 ? $n : -$n;
}

function switchesOverLiterals(int $k): int
{
    $n = 0;
    switch ($k) {
        case 1:
        case 2:
            $n = 1;
            break;
        case 3:
            $n = 2;
    }
    return $k === 2 ? $n : -$n;
}

function switchesOnTrue(?string $s): int
{
    $n = 0;
    switch (true) {
        case is_string($s):
            $n = 1;
            break;
        default:
            $n = 2;
    }
    return $s === null ? $n : -$n;
}

function numericStrings(string $s): int
{
    $n = $s == '1' ? 1 : 2;
    return $s === '1' ? $n : -$n;
}

function matchBesideASwitch(string $a, int $k): int
{
    $n = match ($a) { $a => 0, }; switch (true) { case $k === 1: $n = 1; break; }
    return $n;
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
    assignedAnew(true);
    assignedInOneBranch(1);
    assignedInOneBranch(2);
    assignedInEveryBranch(1);
    assignedInEveryBranch(3);
    assignedACondition(1);
    assignedACondition(2);
    leftThroughFinally(true, true);
    leftThroughFinally(true, false);
    leftThroughFinally(false, false);
    matchesTrue(1, 'a');
    matchesTrue(2, null);
    matchesTrue(2, 'a');
    matchesTrue(3, 'a');
    switchesOverLiterals(1);
    switchesOverLiterals(2);
    switchesOverLiterals(3);
    switchesOverLiterals(4);
    switchesOnTrue('a');
    switchesOnTrue(null);
    numericStrings('1');
    numericStrings('1.0');
    numericStrings('a');
    matchBesideASwitch('a', 1);
    matchBesideASwitch('a', 2);
}
