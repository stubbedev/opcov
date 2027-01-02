--TEST--
Every outcome of the try/catch loops lies on a line of the construct it belongs to, so the loop test of each loop is found at its loop
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures
--FILE--
<?php
require __DIR__ . '/../support/coverage.inc';
$file = __DIR__ . '/fixtures/try_catch.php';
require $file;
$source = file($file, FILE_IGNORE_NEW_LINES);
$outcomes = 0;
$loopTests = 0;
foreach (\opcov\executable([$file])[$file]['functions'] as $key => $function) {
    foreach ($function['outcomes'] as $outcome) {
        $outcomes++;
        $loopTests += in_array($outcome['kind'], ['LoopBack', 'LoopExit'], true) ? 1 : 0;
        echo opcov_short_key($key), ' ', opcov_kind($outcome), ': ', trim($source[$outcome['line'] - 1]), "\n";
    }
}
echo "outcomes: $outcomes, loop tests: $loopTests\n";
?>
--EXPECT--
attempt IfTrue: if ($i < $failures) {
attempt IfFalse: if ($i < $failures) {
guarded_foreach LoopEnter: foreach ($items as $item) {
guarded_foreach LoopSkip: foreach ($items as $item) {
guarded_foreach LoopBack: foreach ($items as $item) {
guarded_foreach LoopExit: foreach ($items as $item) {
guarded_foreach Catch: } catch (Failure $e) {
guarded_foreach Finally: } finally {
guarded_foreach FinallyException: echo '';
guarded_while Catch: } catch (Failure $e) {
guarded_while LoopBack: while ($n > 0) {
guarded_while LoopExit: while ($n > 0) {
retry_for Catch: } catch (Failure $e) {
retry_for LoopBack: for ($i = 0; $i < $tries; $i++) {
retry_for LoopExit: for ($i = 0; $i < $tries; $i++) {
retry_forever Catch: } catch (Failure $e) {
retry_forever LoopBack: while (true) {
retry_forever LoopExit: while (true) {
retry_nested Catch: } catch (Failure $e) {
retry_nested LoopEnter: foreach ($notes as $note) {
retry_nested LoopSkip: foreach ($notes as $note) {
retry_nested LoopBack: foreach ($notes as $note) {
retry_nested LoopExit: foreach ($notes as $note) {
retry_nested LoopBack: for ($i = 0; $i < $tries; $i++) {
retry_nested LoopExit: for ($i = 0; $i < $tries; $i++) {
outcomes: 25, loop tests: 12