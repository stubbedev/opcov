--TEST--
attribute_outside() records the hits taken since the last start(), stop() or attribute_outside() as a bucket after the tests, and re-arms them so the next bucket or test sees them again; hits no bucket claims before start() go to the between_tests bucket, and a bucket without hits is left out
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures/app
--FILE--
<?php
require __DIR__ . '/fixtures/report.inc';
$app = __DIR__ . '/fixtures/app';
require "$app/calc.php";
\opcov\attribute_outside('bootstrap');
sign(-1);
\opcov\attribute_outside('providers', 'Tests\CalcTest');
sign(-1);
\opcov\attribute_outside('class_setup', 'Tests\CalcTest');
add(1, 1);
\opcov\start();
sign(1);
\opcov\stop('Tests\CalcTest::test_sign');
\opcov\reset();
\opcov\attribute_outside('class_setup', 'Tests\IdleTest');
$dir = opcov_report_dir();
\opcov\write_report("$dir/report.json", ['root' => $app]);
$report = json_decode(file_get_contents("$dir/report.json"), true);
opcov_remove_dir($dir);
echo json_encode($report['tests'], JSON_UNESCAPED_SLASHES), "\n";
foreach ($report['files']['calc.php']['lines'] as $line => $hits) {
    echo $line, ': ', $hits === [] ? '-' : implode(', ', $hits), "\n";
}
foreach ($report['files']['calc.php']['functions']['sign']['outcomes'] as $outcome) {
    echo $outcome['kind'], ': ', implode(', ', $outcome['hits']), "\n";
}
--EXPECT--
["Tests\\CalcTest::test_sign",{"bucket":"bootstrap"},{"bucket":"providers","class":"Tests\\CalcTest"},{"bucket":"class_setup","class":"Tests\\CalcTest"},{"bucket":"between_tests"}]
4: 4
9: 0, 2, 3
10: 2, 3
12: 0
15: 1
16: 1
IfTrue: 2, 3
IfFalse: 0
