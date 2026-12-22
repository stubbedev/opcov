<?php
function jumps(): int
{
    top:
    $n = ($n ?? 0) + 1;
    if ($n < 3) {
        goto top;
    }
    return $n;
}

function shrugs(mixed $a): int
{
    if ($a) {
    }
    return 1;
}

function wide(int $bits): int
{
    $set = 0;
    $set += $bits & 1 ? 1 : 0;
    $set += $bits & 2 ? 1 : 0;
    $set += $bits & 4 ? 1 : 0;
    $set += $bits & 8 ? 1 : 0;
    $set += $bits & 16 ? 1 : 0;
    $set += $bits & 32 ? 1 : 0;
    $set += $bits & 64 ? 1 : 0;
    $set += $bits & 128 ? 1 : 0;
    $set += $bits & 256 ? 1 : 0;
    $set += $bits & 512 ? 1 : 0;
    $set += $bits & 1024 ? 1 : 0;
    $set += $bits & 2048 ? 1 : 0;
    $set += $bits & 4096 ? 1 : 0;
    $set += $bits & 8192 ? 1 : 0;
    return $set;
}
