<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Shelved\\Kit\\' => array($vendorDir . '/shelved/kit/src'),
    'Psr\\Container\\' => array($vendorDir . '/psr/container/src'),
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'App\\' => array($baseDir . '/app'),
    'Acme\\Toolkit\\' => array($vendorDir . '/acme/toolkit/src'),
);
