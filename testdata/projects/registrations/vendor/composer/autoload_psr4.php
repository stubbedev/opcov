<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Psr\\Container\\' => array($vendorDir . '/psr/container/src'),
    'Carbon\\' => array($vendorDir . '/nesbot/carbon/src/Carbon'),
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'App\\' => array($baseDir . '/app'),
);
