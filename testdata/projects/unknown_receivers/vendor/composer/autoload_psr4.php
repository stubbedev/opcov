<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\Support\\Facades\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Support/Facades'),
    'Illuminate\\Support\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Collections'),
    'Illuminate\\Database\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Database'),
    'Illuminate\\Foundation\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Foundation'),
    'App\\' => array($baseDir . '/app'),
);
