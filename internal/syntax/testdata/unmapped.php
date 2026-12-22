<?php
class Limits
{
    public $min;
    public $max;
    public function matched($d)
    {
        return match (true) {
            $this->min !== null && $d < 0 => 1,
            $this->max !== null && $d > 0 => 2,
            default => $d,
        };
    }
    public function switched($d)
    {
        switch (true) {
            case $this->min !== null && $d < 0:
                return 1;
            case $this->max !== null && $d > 0:
                return 2;
        }
    }
    public function after_literals($d)
    {
        return match ($d) {
            1 => 1,
            \PHP_INT_MAX => 3,
            $this->min !== null && $d > 0 => 2,
            $this->max !== null && $d > 1 => 4,
            default => $d,
        };
    }
}
function endless($a)
{
    for (;;) {
        do {
            $a++;
        } while ($a < 5);
        if ($a > 6) {
            break;
        }
        for (;;) {
            while ($a < 3) {
                $a++;
            }
            if ($a > 4) {
                break 2;
            }
            $a = $a +
                1;
        }
    }
    return $a;
}
function endless_ends_in_loop($a)
{
    for (;;) {
        if ($a++ > 3) {
            return 1;
        }
        while (
            $a < 2
        ) {
            $a++;
        }
    }
}
function endless_ends_in_folded_loop($a)
{
    for (;;) {
        while (\PHP_INT_SIZE
            === 8) {
            if ($a++ > 3) {
                return $a;
            }
        }
    }
}
function endless_ends_in_call($a)
{
    for (;;) {
        while ($a < 2) {
            $a++;
        }
        {
            $a = max(
                $a,
                fn() =>
                    3
            );
        }
    }
}
function never_repeats($a)
{
    while (true) {
        if ($a) {
            return 1;
        }
        throw new Exception;
    }
}
function for_never_repeats($a)
{
    for ($i = 0; $i < $a; $i++) {
        return $i;
    }
    return -1;
}
function endless_never_repeats($a)
{
    for (;;) {
        return $a;
    }
}
function foreach_never_repeats($a)
{
    foreach ($a as $b) {
        return $b;
    }
}
function on_one_line($a) { while ($a) { if ($a > 1) { return 1; } return 2; } return $a ? 3 : 4; }
function beside_a_loop($a) { while ($a) { $a--; } while ($a < 9) { return 1; } return 2; }
function folded_operands($o, $v)
{
    if (\PHP_INT_SIZE === 8 && \defined('E_ALL') && \E_NOTICE === $o && $v > 1) {
        return 1;
    }
    if (\PHP_INT_SIZE === 4 || !\defined('E_ALL') || \E_NOTICE === $o || $v > 1) {
        return 2;
    }
    return 0;
}
function unknown_constant($o, $v)
{
    if (\defined('OPCOV_NOWHERE') && \E_NOTICE === $o && $v > 1) {
        return 1;
    }
    return 0;
}
