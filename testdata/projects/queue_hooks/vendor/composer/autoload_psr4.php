<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'Laravel\\Telescope\\' => array($vendorDir . '/laravel/telescope/src'),
    'App\\' => array($baseDir . '/app'),
);
