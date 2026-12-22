--TEST--
Without opcov.path_coverage the report has no paths and no opcode carries a path probe
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/app.php
--FILE--
<?php
require __DIR__ . '/fixtures/paths.inc';
$app = __DIR__ . '/fixtures/app.php';
require $app;
opcov_test('both', fn() => both(true, false));
var_dump(array_filter(opcov_functions($app), fn(array $function): bool => array_key_exists('paths', $function)));
$roles = array_merge(...array_column(\opcov\get_debug_info($app)['probes'], 'roles'));
var_dump(array_intersect($roles, ['PathEntry', 'PathExit']));
--EXPECT--
array(0) {
}
array(0) {
}
