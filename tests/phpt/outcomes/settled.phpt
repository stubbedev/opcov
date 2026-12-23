--TEST--
An outcome that first happens long after the other outcomes of its branch or loop were seen is still reported, once in every test it happens in
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/settled.php
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$file = __DIR__ . '/fixtures/settled.php';
require $file;
$repeat = static function (callable $call): void {
    for ($i = 0; $i < 50; $i++) {
        $call();
    }
};
$scenarios = [
    'else after 50 thens' => static function () use ($repeat): void {
        $repeat(static fn () => either(true));
        either(false);
    },
    'only then' => static fn () => $repeat(static fn () => either(true)),
    'only else' => static fn () => $repeat(static fn () => either(false)),
    'an if without else falls through after 50 thens' => static function () use ($repeat): void {
        $repeat(static fn () => only_then(true));
        only_then(false);
    },
    'the last match arm after 50 others' => static function () use ($repeat): void {
        $repeat(static fn () => picked(1));
        picked(9);
    },
    'yield from first in its branch' => static function () use ($repeat): void {
        $repeat(static fn () => iterator_to_array(delegated(false), false));
        iterator_to_array(delegated(true), false);
    },
    'a throw after 50 returns' => static function () use ($repeat): void {
        $repeat(static fn () => fails(false));
        fails(true);
    },
    'an empty array after 50 full ones' => static function () use ($repeat): void {
        $repeat(static fn () => each_of([1, 2]));
        each_of([]);
    },
    'an empty iterator after 50 full ones' => static function () use ($repeat): void {
        $repeat(static fn () => each_of(new ArrayIterator([1, 1])));
        each_of(new ArrayIterator([]));
    },
    'two elements after 50 single ones' => static function () use ($repeat): void {
        $repeat(static fn () => each_of([1]));
        each_of([1, 2]);
    },
    'for runs zero times after 50 long runs' => static function () use ($repeat): void {
        $repeat(static fn () => counting(3));
        counting(0);
    },
    'for only runs long' => static fn () => $repeat(static fn () => counting(3)),
    'the inner loop runs zero times in the last outer iteration' => static fn () => nested(4, 3),
    'do-while repeats after 50 single runs' => static function () use ($repeat): void {
        $repeat(static fn () => repeated(1));
        repeated(2);
    },
    'only the deepest activation runs zero times' => static fn () => descending(3, 4),
];
foreach ([1, 2] as $round) {
    foreach ($scenarios as $name => $scenario) {
        echo "$round: $name\n", opcov_branches($file, $scenario);
    }
}
--EXPECT--
1: else after 50 thens
  either: IfTrue@7 IfFalse@7
1: only then
  either: IfTrue@7
1: only else
  either: IfFalse@7
1: an if without else falls through after 50 thens
  only_then: IfTrue@17 IfFalse@17
1: the last match arm after 50 others
  picked: MatchArm(1)@25 MatchArm(2)@25
1: yield from first in its branch
  delegated: IfTrue@34 IfFalse@34
1: a throw after 50 returns
  fails: IfTrue@44 IfFalse@44 Catch@49
1: an empty array after 50 full ones
  each_of: LoopEnter@57 LoopBack@57 LoopExit@57 IfTrue@58 IfFalse@58 Foreach@57:zero Foreach@57:second
1: an empty iterator after 50 full ones
  each_of: LoopEnter@57 LoopSkip@57 LoopBack@57 LoopExit@57 IfTrue@58 Foreach@57:zero Foreach@57:second
1: two elements after 50 single ones
  each_of: LoopEnter@57 LoopBack@57 LoopExit@57 IfTrue@58 IfFalse@58 Foreach@57:second
1: for runs zero times after 50 long runs
  counting: LoopBack@70 LoopExit@70 PreTest@70:zero PreTest@70:second
1: for only runs long
  counting: LoopBack@70 LoopExit@70 PreTest@70:second
1: the inner loop runs zero times in the last outer iteration
  nested: LoopBack@80 LoopExit@80 LoopBack@79 LoopExit@79 PreTest@80:zero PreTest@80:second PreTest@79:second
1: do-while repeats after 50 single runs
  repeated: LoopBack@93 LoopExit@93 PostTest@92:second
1: only the deepest activation runs zero times
  descending: IfTrue@101 IfFalse@101 LoopBack@100 LoopExit@100 PreTest@100:zero PreTest@100:second
2: else after 50 thens
  either: IfTrue@7 IfFalse@7
2: only then
  either: IfTrue@7
2: only else
  either: IfFalse@7
2: an if without else falls through after 50 thens
  only_then: IfTrue@17 IfFalse@17
2: the last match arm after 50 others
  picked: MatchArm(1)@25 MatchArm(2)@25
2: yield from first in its branch
  delegated: IfTrue@34 IfFalse@34
2: a throw after 50 returns
  fails: IfTrue@44 IfFalse@44 Catch@49
2: an empty array after 50 full ones
  each_of: LoopEnter@57 LoopBack@57 LoopExit@57 IfTrue@58 IfFalse@58 Foreach@57:zero Foreach@57:second
2: an empty iterator after 50 full ones
  each_of: LoopEnter@57 LoopSkip@57 LoopBack@57 LoopExit@57 IfTrue@58 Foreach@57:zero Foreach@57:second
2: two elements after 50 single ones
  each_of: LoopEnter@57 LoopBack@57 LoopExit@57 IfTrue@58 IfFalse@58 Foreach@57:second
2: for runs zero times after 50 long runs
  counting: LoopBack@70 LoopExit@70 PreTest@70:zero PreTest@70:second
2: for only runs long
  counting: LoopBack@70 LoopExit@70 PreTest@70:second
2: the inner loop runs zero times in the last outer iteration
  nested: LoopBack@80 LoopExit@80 LoopBack@79 LoopExit@79 PreTest@80:zero PreTest@80:second PreTest@79:second
2: do-while repeats after 50 single runs
  repeated: LoopBack@93 LoopExit@93 PostTest@92:second
2: only the deepest activation runs zero times
  descending: IfTrue@101 IfFalse@101 LoopBack@100 LoopExit@100 PreTest@100:zero PreTest@100:second
