<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Spatie\\LaravelData\\' => array($vendorDir . '/spatie/laravel-data/src'),
    'Laravel\\Mcp\\' => array($vendorDir . '/laravel/mcp/src'),
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'App\\' => array($baseDir . '/app'),
);
