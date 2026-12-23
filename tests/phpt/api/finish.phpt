--TEST--
finish() records a test as stop() and reset() do, without building the hits: the reports are the same, and it refuses what they refuse
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$script = <<<'PHP'
<?php
require getenv('OPCOV_WORK');
$end = getenv('OPCOV_END') === 'finish'
    ? static fn (?string $test) => \opcov\finish($test)
    : static function (?string $test): void {
        \opcov\stop($test);
        \opcov\reset();
    };
foreach (['T::one' => 1, 'T::discarded' => 4, 'T::three' => 3, 'T::one#again' => 0] as $test => $n) {
    \opcov\start();
    work($n);
    $end($test === 'T::discarded' ? null : explode('#', $test)[0]);
}
\opcov\write_report(getenv('OPCOV_REPORT'), ['absolute_paths' => true]);
PHP;
putenv('OPCOV_WORK=' . __DIR__ . '/fixtures/work.php');
$reports = [];
foreach (['finish', 'stop'] as $end) {
    $report = tempnam(sys_get_temp_dir(), 'opcov-finish-');
    putenv("OPCOV_END=$end");
    putenv("OPCOV_REPORT=$report");
    echo opcov_child($script, ['opcov.enabled' => '1', 'opcov.collect_paths' => __DIR__ . '/fixtures']);
    $reports[] = file_get_contents($report);
    unlink($report);
}
var_dump($reports[0] === $reports[1], json_decode($reports[0], true)['tests']);
require __DIR__ . '/fixtures/work.php';
\opcov\start();
work(1);
var_dump(\opcov\finish('T::t'));
foreach ([[], ['']] as $arguments) {
    try {
        \opcov\finish(...$arguments);
    } catch (Throwable $error) {
        echo $error::class, ': ', $error->getMessage(), "\n";
    }
}
--EXPECT--
bool(true)
array(2) {
  [0]=>
  string(6) "T::one"
  [1]=>
  string(8) "T::three"
}
NULL
LogicException: opcov\finish() was called without opcov\start()
ValueError: opcov\finish(): Argument #1 ($test) must not be empty
