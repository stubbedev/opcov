--TEST--
A foreach over a generator that yields nothing runs zero times, also when the generator's body throws and catches an exception before it finishes: the exception ends no decision of the frame running the foreach
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$file = __DIR__ . '/fixtures/generator_rewind.php';
require $file;
$runs = [
    'quiet generator, nothing yielded' => static fn () => each_quiet([]),
    'resolving generator, nothing yielded' => static fn () => each_resolving([]),
    'resolving generator, two chunks' => static fn () => each_resolving([1, 2, 3]),
];
foreach ($runs as $name => $run) {
    echo $name, "\n", opcov_branches($file, $run);
}
?>
--EXPECT--
quiet generator, nothing yielded
  each_quiet: LoopSkip@42 Foreach@42:zero
  quiet_chunks: LoopEnter@25 LoopExit@25 Foreach@25:zero
resolving generator, nothing yielded
  each_resolving: LoopSkip@33 Foreach@33:zero
  resolve: Catch@10
  resolving_chunks: LoopEnter@18 LoopExit@18 Foreach@18:zero
resolving generator, two chunks
  each_resolving: LoopEnter@33 LoopBack@33 LoopExit@33 Foreach@33:second
  resolve: Catch@10
  resolving_chunks: LoopEnter@18 LoopBack@18 LoopExit@18 Foreach@18:second
