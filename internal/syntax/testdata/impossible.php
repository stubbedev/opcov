<?php
function g(?int $a, ?int $b, bool $c): int
{
    if ($c) { // opcov: impossible IfFalse callers always pass true
        $a = $a ?? 1; // opcov: impossible CoalesceFallback a is set when c is
    }
    $d = match ($a) { // opcov: impossible MatchArm(1) a is never 2
        1 => 1,
        2 => 2,
        default => 3,
    };
    $e = $a ?? $b ?? 0; // opcov: impossible CoalesceFallback two of them
    if ($c) { // opcov: impossible LoopSkip not a branch outcome
    }
    if ($c) { // opcov: impossible MatchNoArm no match here
    }
    if ($c) { // opcov: impossible IfTrue
    }
    $f = 1; // opcov: impossible nothing is named
    return $d + $e + $f;
} // opcov: impossible g always throws before its end
