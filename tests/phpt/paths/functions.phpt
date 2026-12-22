--TEST--
The report the tests of internal/paths read is the report the extension writes for their functions
--SKIPIF--
<?php
if (PHP_VERSION_ID < 80500 || PHP_VERSION_ID >= 80600) {
    die('skip the committed report holds the opcode positions of PHP 8.5');
}
--INI--
opcov.enabled=1
opcov.path_coverage=1
opcov.collect_paths={PWD}/../../../internal/paths/testdata/functions.php
--FILE--
<?php
require __DIR__ . '/fixtures/paths.inc';
$testdata = realpath(__DIR__ . '/../../../internal/paths/testdata');
require "$testdata/functions.php";
opcov_test('Tests\Paths::exercise', exercise(...));
$dir = opcov_report_dir();
\opcov\write_report("$dir/report.json", ['root' => $testdata]);
$written = json_decode(file_get_contents("$dir/report.json"), true)['files'];
if ($update = getenv('OPCOV_UPDATE_FIXTURES')) {
    file_put_contents($update, strtr(file_get_contents("$dir/report.json"), [ini_get('opcov.collect_paths') => 'functions.php', $testdata => '/srv/app']));
}
opcov_remove_dir($dir);
var_dump($written === json_decode(file_get_contents("$testdata/functions.json"), true)['files']);
--EXPECT--
bool(true)
