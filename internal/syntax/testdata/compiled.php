<?php
namespace Compiled;

use const PHP_VERSION_ID;

function foldedOperand($a, $b)
{
    if (PHP_VERSION_ID >= 80400 && $a && $b) {
        return 1;
    }
    return $a && ('/' !== \DIRECTORY_SEPARATOR || $b);
}

function skippedOperand($a, $b)
{
    if (!(\PHP_OS_FAMILY === 'None' || \PHP_VERSION_ID > 1) ||
        $a) {
        return $b;
    }
    return \PHP_VERSION_ID < 1 && ($a || $b) || $a && $b;
}

function definedOperand($a, $b)
{
    return $a && (\defined('PHP_VERSION_ID') || $b);
}

function unresolvedConstant($a, $b)
{
    return \UNKNOWN_SETTING && $a && $b;
}

function arrayItems($a, $b)
{
    return [
        'plain' => $a,
        'null' => $a === null ? 1 : 2,
        'false' => $b !== FALSE ? 3 : 4,
        'variable' => 0 < $a ? 5 : 6,
        'called' => f($a, false) ? 7 : 8,
    ];
}

function arrayConstants($a)
{
    return [
        'class' => $a[Local::KEY] ?? 1,
        'foreign' => $a[Unknown::KEY] ?? 2,
        'fixed' => \PHP_VERSION_ID > 1 ? 3 : 4,
    ];
}

class Local
{
    const KEY = 'key';

    public function runtimeArguments($a, $b)
    {
        if ($a->m(
            $a,
            $b,
        )) {
            return 1;
        }
        return $this->unknown(
            $a,
            $b,
        ) ?? 2;
    }

    public function compiledArguments($a, $b)
    {
        return $this->known(
            $a,
            $b,
        ) ?? \strrev(
            $a . $b
        ) ?: \strcmp(
            $a,
            $b
        ) ?: 1;
    }

    private function known($a, $b)
    {
        return $a;
    }
}

function assigned($a)
{
    if ($b = $a->m()
        ->n('x')) {
        return $b;
    }
    return 0;
}

function searched($a)
{
    if (\in_array($a, [
        'x',
        'y',
    ], true)) {
        return 1;
    }
    return 0;
}

function closureArgument($a)
{
    return g($a ?? 1, function () {
        return 2;
    }) ?? 3;
}

function endlessFor($a)
{
    for ($i = 0;; ++$i) {
        foreach ($a as $b) {
            if (!$b) {
                continue 2;
            }
        }
        return $i;
    }
}

function nestedFinally()
{
    try {
        f();
    } finally {
        try {
            g();
        } finally {
            h();
        }
    }
}

function nestedTables($a, $b)
{
    return match ($a) {
        'x' => match ($b) {
            1 => 'one',
            2 => 'two',
        },
        'y' => 'three',
    };
}

function nestedTests($a, $b)
{
    return match (true) {
        $a => match (true) { $b => 1, default => 2 },
        $b => 3,
    };
}

function foldedTests($a)
{
    return match (
        $a
    ) {
        true => 1,
        false => 2,
        default => 3,
    };
}

function foldedOperandsOfTests($a)
{
    return match (true) {
        $a === null => 1,
        $a === false => 2,
    };
}

function shortCircuitedCondition($a)
{
    if (\PHP_VERSION_ID > 1 ||
        $a) {
        return 1;
    }
    return 0;
}

function replacedTernary($a)
{
    return [(\PHP_VERSION_ID > 1 ? 1 : 2) + ($a ? 3 : 4)];
}

function singleTest($a)
{
    return match ($a) {
        'x' => match ($a) { 'x' => 1, 'y' => 2 },
    };
}

function undefinedTests($a)
{
    return match ($a) {
        \UNKNOWN_SETTING => 1,
        \PHP_VERSION_ID => 2,
    };
}

function unresolvedBesideSkipped($a, $b)
{
    return [\UNKNOWN_SETTING && $a, \PHP_VERSION_ID > 1 || ($a && $b)];
}

function floatTests($a)
{
    return match ($a) {
        1.5 => 1,
        2 => 2,
    };
}

function nestedMisses($a, $b)
{
    return match (true) {
        $a => match (true) { $b => 1 },
        $b => 3,
    };
}
