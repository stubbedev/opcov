<?php
lazy(true);
opcov_test('both', function () {
    both(true, true);
    both(false, false);
});
opcov_test('both again', function () {
    both(true, true);
});
opcov_test('each', function () {
    each([]);
    each([1]);
    each([1, 2]);
    each([1, 2, 3, 4]);
    each([20]);
    each([1, 20]);
    each([1, 2, 20]);
});
opcov_test('fact', fn() => fact(3));
opcov_test('gen', function () {
    $left = gen(2);
    $right = gen(5);
    foreach ($left as $_) {
        $right->current();
    }
    $right->send(true);
    $dropped = gen(3);
    $dropped->current();
});
opcov_test('risky', function () {
    risky(false, true);
    risky(true, false);
    risky(false, false);
});
opcov_test('unwinds', function () {
    try {
        unwinds(true);
    } catch (LogicException) {
    }
    unwinds(false);
});
opcov_test('around', fn() => around());
opcov_test('lazy', function () {
    lazy(true);
    lazy(false);
});
opcov_test('same', function () {
    same(new ArrayObject([1]));
    same(new ArrayObject([2]));
});
opcov_test('fibers', function () {
    $run = function (bool $a): void {
        foreach (gen(2) as $_) {
            Fiber::suspend();
        }
        both($a, !$a);
    };
    $one = new Fiber($run);
    $two = new Fiber($run);
    $one->start(true);
    $two->start(false);
    $one->resume();
    $two->resume();
    $one->resume();
    $two->resume();
});
foreach (['both', 'each', 'fact', 'gen', 'risky', 'fails', 'unwinds', 'around', 'lazy', 'same'] as $function) {
    opcov_paths($app, $function);
}
