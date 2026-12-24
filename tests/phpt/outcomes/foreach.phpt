--TEST--
A foreach over an array reports the outcomes it took, also when an element is a hole or assigning it throws or runs code
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/foreach.php
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$file = __DIR__ . '/fixtures/foreach.php';
require $file;
foreach (require __DIR__ . '/fixtures/foreach.inc' as $name => $scenario) {
    echo "$name\n", opcov_branches($file, $scenario);
}
--EXPECT--
an array whose last elements were unset
  walk: LoopEnter@30 LoopBack@30 LoopExit@30
an array whose first elements were unset
  walk: LoopEnter@30 LoopBack@30 LoopExit@30
an array whose elements were all unset
  walk: LoopEnter@30 LoopExit@30 Foreach@30:zero
a keyed array with holes
  walk: LoopEnter@30 LoopBack@30 LoopExit@30
a keyed array with nothing left
  walk: LoopEnter@30 LoopExit@30 Foreach@30:zero
objects released quietly
  release: LoopEnter@39 LoopBack@39 LoopExit@39 Foreach@39:second
  Fragile::__destruct: IfFalse@13
the first element replaces an object whose destructor throws
threw LogicException
  replace: LoopEnter@58
  Fragile::__destruct: IfTrue@13
the second element replaces an object whose destructor throws
threw LogicException
  release: LoopEnter@39 LoopBack@39
  Fragile::__destruct: IfTrue@13
the last element replaces an object whose destructor throws
threw LogicException
  release: LoopEnter@39 LoopBack@39 Foreach@39:second
  Fragile::__destruct: IfTrue@13 IfFalse@13
a destructor runs the same loop
  replace: LoopEnter@58 LoopBack@58 LoopExit@58 Foreach@58:second
  walk: LoopEnter@30 LoopBack@30 LoopExit@30
a destructor runs the loop that releases it
  walk: LoopEnter@30 LoopBack@30 LoopExit@30 Foreach@30:second
found first
  find: LoopEnter@48 LoopBack@48 IfTrue@49 CoalesceValue@53
found last of many
  find: LoopEnter@48 LoopBack@48 IfTrue@49 IfFalse@49 CoalesceValue@53 Foreach@48:second
not found after many
  find: LoopEnter@48 LoopBack@48 LoopExit@48 IfTrue@49 IfFalse@49 CoalesceValue@53 Foreach@48:second
nothing to find after many
  find: LoopEnter@48 LoopBack@48 LoopExit@48 IfFalse@49 CoalesceFallback@53 CoalesceValue@53 Foreach@48:zero Foreach@48:second
a typed reference refuses the first element
threw TypeError
  typed: LoopEnter@70
a typed reference refuses the second element
threw TypeError
  typed: LoopEnter@70 LoopBack@70
destructured rows
  pairs: LoopEnter@79 LoopBack@79 LoopExit@79 Foreach@79:second
