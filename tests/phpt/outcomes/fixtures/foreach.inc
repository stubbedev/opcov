<?php
$without = static function (array $values, int|string ...$keys): array {
    foreach ($keys as $key) {
        unset($values[$key]);
    }
    return $values;
};
return [
    'an array whose last elements were unset' => static fn () => walk($without([1, 2, 3], 1, 2)),
    'an array whose first elements were unset' => static fn () => walk($without([1, 2, 3], 0, 1)),
    'an array whose elements were all unset' => static fn () => walk($without([1, 2, 3], 0, 1, 2)),
    'a keyed array with holes' => static fn () => walk($without(['a' => 1, 'b' => 2, 'c' => 3], 'a', 'c')),
    'a keyed array with nothing left' => static fn () => walk($without(['a' => 1], 'a')),
    'objects released quietly' => static fn () => release(static fn () => new Fragile(false), 5),
    'the first element replaces an object whose destructor throws' => static fn () => replace(new Fragile(true), [1, 2]),
    'the second element replaces an object whose destructor throws' => static fn () => release(static fn (int $number) => new Fragile($number === 1), 4),
    'the last element replaces an object whose destructor throws' => static fn () => release(static fn (int $number) => new Fragile($number === 3), 4),
    'a destructor runs the same loop' => static fn () => replace(new Reentrant(), [new Reentrant(), 2, 3]),
    'a destructor runs the loop that releases it' => static fn () => walk([new Reentrant(), new Reentrant(), 3]),
    'found first' => static fn () => find([1, 2, 3], 1),
    'found last of many' => static fn () => find(range(1, 50), 50),
    'not found after many' => static function (): void {
        find(range(1, 50), 50);
        find(range(1, 50), 51);
    },
    'nothing to find after many' => static function (): void {
        find(array_fill(0, 50, [1]), [2]);
        find([], 1);
    },
    'a typed reference refuses the first element' => static fn () => typed(['x', 1]),
    'a typed reference refuses the second element' => static fn () => typed([1, 'x']),
    'destructured rows' => static fn () => pairs([[1, 2], [3, 4], [5, 6]]),
];
