<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'Database\\Factories\\' => array($baseDir . '/database/factories'),
    'App\\' => array($baseDir . '/app'),
);
