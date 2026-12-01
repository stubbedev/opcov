<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'PHPUnit\\' => array($vendorDir . '/phpunit/phpunit/src'),
    'App\\' => array($baseDir . '/app'),
    'Tests\\' => array($baseDir . '/tests'),
);
