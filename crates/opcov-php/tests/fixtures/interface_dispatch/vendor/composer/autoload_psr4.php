<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'Psr\\Container\\' => array($vendorDir . '/psr/container/src'),
    'Acme\\Kit\\' => array($vendorDir . '/acme/kit/src'),
    'App\\' => array($baseDir . '/app'),
);
