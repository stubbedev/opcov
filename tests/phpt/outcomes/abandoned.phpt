--TEST--
A branch an exception leaves before it is decided reports nothing, also when later calls reuse its frame: a catch that does not match, and a foreach whose iterator throws
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/abandoned.php
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$file = __DIR__ . '/fixtures/abandoned.php';
require $file;
$scenarios = [
    'the catch never matches' => static function (): void {
        catches_logic(null);
        for ($i = 0; $i < 3; $i++) {
            try {
                catches_logic(new RuntimeException());
            } catch (RuntimeException) {
            }
            catches_logic(null);
        }
    },
    'the catch matches a subclass' => static fn () => catches_logic(new DomainException()),
    'the third catch matches, the second names a class that is not loaded' => static fn () => catches_either(new RuntimeException()),
    'the loop never ends normally' => static function (): void {
        walks(new ArrayIterator([]));
        for ($i = 0; $i < 3; $i++) {
            try {
                walks(throwing(1));
            } catch (RuntimeException) {
            }
            walks(new ArrayIterator([]));
        }
    },
    'the iterator catches its own exception' => static fn () => walks(catching()),
];
foreach ($scenarios as $name => $scenario) {
    echo "$name\n", opcov_branches($file, $scenario);
}
--EXPECT--
the catch never matches
  catches_logic: IfTrue@9 IfFalse@9
the catch matches a subclass
  catches_logic: IfTrue@9 Catch@13
the third catch matches, the second names a class that is not loaded
  catches_either: Catch@26
the loop never ends normally
  throwing: LoopBack@42 LoopExit@42
  walks: LoopEnter@34 LoopSkip@34 LoopBack@34 Foreach@34:zero
the iterator catches its own exception
  catching: Catch@53
  walks: LoopEnter@34 LoopBack@34 LoopExit@34 Foreach@34:second
