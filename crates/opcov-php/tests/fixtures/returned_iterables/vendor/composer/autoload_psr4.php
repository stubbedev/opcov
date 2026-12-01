<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\Support\\' => array($vendorDir . '/laravel/framework/src/Illuminate/Collections'),
    'App\\' => array($baseDir . '/app'),
);
