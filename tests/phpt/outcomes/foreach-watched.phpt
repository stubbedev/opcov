--TEST--
A foreach reports the same outcomes whether the extension reads the array or watches the next opcode
--SKIPIF--
<?php
if (!function_exists('opcov\selftest_force_watch')) {
    die('skip needs the engine-selftest feature');
}
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/foreach.php
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$file = __DIR__ . '/fixtures/foreach.php';
require $file;
$scenarios = require __DIR__ . '/fixtures/foreach.inc';
$watches = static fn (): int => \opcov\get_status()['counters']['watches_installed'];
$run = static function (string $name) use ($file, $scenarios): string {
    ob_start();
    $branches = opcov_branches($file, $scenarios[$name]);
    return ob_get_clean() . $branches;
};
$read = array_map($run, array_combine(array_keys($scenarios), array_keys($scenarios)));
$before = $watches();
$run('not found after many');
echo 'watches while reading: ', $watches() - $before, "\n";
\opcov\selftest_force_watch();
$before = $watches();
foreach ($read as $name => $branches) {
    if ($run($name) !== $branches) {
        echo "$name differs\n", $branches;
    }
}
echo 'watches when forced: ', $watches() > $before ? 'some' : 'none', "\n";
--EXPECT--
watches while reading: 0
watches when forced: some
