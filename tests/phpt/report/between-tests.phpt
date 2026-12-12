--TEST--
hits taken outside every test and every bucket (a destructor the garbage collector runs between two tests, or after the last one) are recorded in the between_tests bucket instead of being dropped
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
\opcov\reset();
gc_collect_cycles();
\opcov\start();
hold('second');
\opcov\stop('Tests\HolderTest::test_second');
\opcov\reset();
gc_collect_cycles();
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
destructed after the last test
["Tests\\HolderTest::test_first","Tests\\HolderTest::test_second",{"bucket":"between_tests"}]
6: 0, 1
8: 0, 1
9: 0, 1
13: 2
14: 2
15: 2
17: 2
18: 2
23: 0, 1
24: 0, 1
