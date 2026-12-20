<?php
$a = match ($x) {
    1 => 'one',
    2, 3 => 'many',
    -4 => 'neg',
    default => 'other',
};
$b = match (true) {
    $x > 1 => foo(),
    default => bar(),
};
$c = match ($this->x) {
    'a' => 1,
};
$d = foo(match ($x) {
    A::B => 1,
    default => 2,
});
$e = match ($y) { 1 => 2 };
$f = match (
    $z
) {
    1 => 'a', 2 => 'b',
}
    . 'x';
