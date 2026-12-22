--TEST--
With opcov.path_coverage=1 the report lists, per function, each path a test took: loops count as zero, one or two and more iterations, recursion, generators and fibers keep their activations apart, a handler starts a path of its own, and an activation an exception cuts short records none
--INI--
opcov.enabled=1
opcov.path_coverage=1
opcov.collect_paths={PWD}/fixtures/app.php
--FILE--
<?php
require __DIR__ . '/fixtures/paths.inc';
$app = __DIR__ . '/fixtures/app.php';
require $app;
require __DIR__ . '/fixtures/scenario.inc';
--EXPECT--
both
  0: IfTrue IfTrue <- both, both again
  0: IfTrue IfFalse <- fibers
  0: IfFalse IfTrue <- fibers
  0: IfFalse IfFalse <- both
  gaps: none
each
  0: LoopBack IfTrue <- each
  0: LoopBack IfFalse LoopBack LoopExit <- each
  0: LoopBack IfFalse LoopBack IfTrue <- each
  0: LoopBack IfFalse LoopExit <- each
  0: LoopExit <- each
  gaps: none
fact
  0: IfTrue <- fact
  0: IfFalse <- fact
  gaps: none
gen
  0: LoopBack IfTrue <- gen
  0: LoopBack IfFalse LoopBack LoopExit <- fibers, gen
  gaps: none
risky
  0: IfTrue Finally IfTrue <- risky
  0: IfFalse Finally IfFalse <- risky
  1: Catch IfTrue Finally IfFalse <- risky
  gaps: none
fails
  0: IfTrue <- risky, unwinds
  0: IfFalse <- risky, unwinds
  gaps: none
unwinds
  0: IfFalse IfFalse <- unwinds
  gaps: none
around
  0: CoalesceFallback LoopBack LoopExit <- around
  gaps: none
lazy
  0: IfTrue <- lazy, (between_tests)
  0: IfFalse <- lazy
  gaps: none
same
  0: IfTrue <- same
  0: IfFalse <- same
  gaps: none
