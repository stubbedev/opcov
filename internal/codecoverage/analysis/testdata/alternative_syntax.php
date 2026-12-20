<?php
if ($a): foo(); elseif ($b): bar(); else: baz(); endif;
if ($a) foo(); else if ($b) bar(); else { }
;
foo() ?>
<?= $x ?>
<?php foo(); ?>
<?php
switch ($x) { case 1: a(); default: b(); }
declare(ticks=1);
use A\{B, C as D};
$f = static fn&(int ...$a) => $a;
do { } while (0);
for ($i = 0; $i < 1; $i++);
foreach ($a as $k => &$v) {}
{ x(); }
function g() { static $a = 1; global $b; }
$s = "a {$b} $c[1] ${d}";
foo(...$x, name: 1);
