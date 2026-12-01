<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'pest' => $vendorDir . '/pestphp/pest/src/Functions.php',
    'app-helpers' => $baseDir . '/app/Support/helpers.php',
    'helpers' => $vendorDir . '/laravel/framework/src/Illuminate/Foundation/helpers.php',
);
