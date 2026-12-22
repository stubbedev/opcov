<?php
function match_first($a, $b) { $r = match ($a) { 1 => 'x', 2 => 'y', default => 'z' }; switch (true) { case $b === 1: return $r . 'p'; case $b === 2: return $r . 'q'; default: return $r; } }
function match_in_a_case($a, $b) { switch (true) { case $b === 1: return match ($a) { 1 => 'x', default => 'z' }; default: return 'd'; } }
function default_in_the_middle($a)
{
    switch (\true) {
        case $a === 1:
            return 'one';
        default:
            return 'many';
        case $a === 2:
            return 'two';
    }
}
function shared_with_default($a)
{
    switch (true) {
        case $a === 1:
            return 'one';
        case $a === 2:
        default:
            return 'other';
    }
}
function loose($a, $b) { $r = match ($a) { 1 => 'x', default => 'z' }; switch ($b) { case 1: return $r . 'p'; default: return $r; } }
function empty_first_cases($a)
{
    switch (true) {
        case $a === 1:
        case $a === 2:
        case $a === 3:
            return 'few';
        default:
            return 'many';
    }
}
function folded_cases($a)
{
    switch ($a) {
        case \STR_PAD_LEFT:
            return 'left';
        case 7:
            return 'seven';
        case \STR_PAD_RIGHT:
            return 'right';
    }
}
function folded_inside_folded($a, $b)
{
    switch ($a) {
        case \STR_PAD_LEFT:
            switch ($b) {
                case \STR_PAD_LEFT:
                    return 'both';
            }
        case \STR_PAD_RIGHT:
            return 'right';
    }
}
