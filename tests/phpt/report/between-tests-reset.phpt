--TEST--
hits taken outside every test after stop() and before reset() (a destructor the garbage collector runs while the runner resets) are recorded in the between_tests bucket by reset() instead of being re-armed and dropped
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/gc
zend.enable_gc=1
--FILE--
<?php
require __DIR__ . '/fixtures/report.inc';
$gc = __DIR__ . '/fixtures/gc';
require "$gc/holder.php";
\opcov\attribute_outside('bootstrap');
\opcov\start();
hold('first');
\opcov\stop('Tests\HolderTest::test_first');
gc_collect_cycles();
\opcov\reset();
\opcov\start();
\opcov\stop('Tests\HolderTest::test_second');
\opcov\reset();
$dir = opcov_report_dir();
\opcov\write_report("$dir/report.json", ['root' => $gc]);
$report = json_decode(file_get_contents("$dir/report.json"), true);
opcov_remove_dir($dir);
echo json_encode($report['tests'], JSON_UNESCAPED_SLASHES), "\n";
foreach ($report['files']['holder.php']['lines'] as $line => $hits) {
    echo $line, ': ', $hits === [] ? '-' : implode(', ', $hits), "\n";
}
--EXPECT--
destructed between the tests
["Tests\\HolderTest::test_first","Tests\\HolderTest::test_second",{"bucket":"between_tests"}]
6: 0
8: 0
9: 0
13: 2
14: 2
15: 2
17: -
18: -
23: 0
24: 0
