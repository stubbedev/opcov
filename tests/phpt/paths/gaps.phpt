--TEST--
A function whose paths opcov cannot record completely names the reason in its gaps instead of dropping paths silently
--SKIPIF--
<?php
if (!function_exists('opcov\selftest_force_watch')) {
    die('skip needs the engine-selftest feature');
}
--INI--
opcov.enabled=1
opcov.path_coverage=1
opcov.collect_paths={PWD}/fixtures/gaps.php
--FILE--
<?php
require __DIR__ . '/fixtures/paths.inc';
$gaps = __DIR__ . '/fixtures/gaps.php';
require $gaps;
opcov_test('jumps', fn() => jumps());
opcov_test('shrugs', fn() => shrugs(true));
opcov_paths($gaps, 'jumps');
opcov_paths($gaps, 'shrugs');
opcov_test('wide', function () {
    for ($bits = 0; $bits < 1 << 14; $bits++) {
        wide($bits);
    }
});
$wide = opcov_functions($gaps)['wide']['paths'];
var_dump(count($wide['graph']['nodes']), count($wide['taken']) < 1 << 14, $wide['gaps']);
\opcov\selftest_force_watch();
opcov_test('shrugs unseen', fn() => shrugs(false));
opcov_paths($gaps, 'shrugs');
--EXPECT--
jumps
  gaps: entry_in_loop
shrugs
  0: IfTrue <- shrugs
  gaps: none
int(15)
bool(true)
array(1) {
  [0]=>
  string(14) "too_many_paths"
}
shrugs
  0: IfTrue <- shrugs
  gaps: unresolved_outcome
