<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\Foundation\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Foundation'),
    'Illuminate\\Support\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Collections'),
    'Illuminate\\Database\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Database'),
    'App\\' => array($baseDir . '/app'),
);
