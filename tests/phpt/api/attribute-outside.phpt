--TEST--
attribute_outside() refuses an unknown bucket, a missing, empty or unexpected class, and a call while collecting
--INI--
opcov.enabled=1
opcov.collect_paths={PWD}/fixtures
--FILE--
<?php
foreach ([
    "unknown bucket" => static fn () => \opcov\attribute_outside('teardown'),
    "providers without a class" => static fn () => \opcov\attribute_outside('providers'),
    "class setup with an empty class" => static fn () => \opcov\attribute_outside('class_setup', ''),
    "bootstrap with a class" => static fn () => \opcov\attribute_outside('bootstrap', 'Tests\CalcTest'),
    "while collecting" => static function (): void {
        \opcov\start();
        try {
            \opcov\attribute_outside('bootstrap');
        } finally {
            \opcov\stop();
        }
    },
] as $case => $call) {
    try {
        $call();
        echo "$case: no error\n";
    } catch (ValueError | LogicException $e) {
        echo "$case: ", get_class($e), ": ", $e->getMessage(), "\n";
    }
}
--EXPECT--
unknown bucket: ValueError: opcov\attribute_outside(): unknown bucket "teardown"; buckets are bootstrap, providers, class_setup, between_tests
providers without a class: ValueError: opcov\attribute_outside(): the bucket providers requires a class
class setup with an empty class: ValueError: opcov\attribute_outside(): bucket classes must not be empty
bootstrap with a class: ValueError: opcov\attribute_outside(): the bucket bootstrap takes no class
while collecting: LogicException: opcov\attribute_outside() was called while collecting; call opcov\stop() first
