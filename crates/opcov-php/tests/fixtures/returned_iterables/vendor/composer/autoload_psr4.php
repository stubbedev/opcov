<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\Foundation\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Foundation'),
    'Illuminate\\Support\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Collections'),
    'App\\' => array($baseDir . '/app'),
);
