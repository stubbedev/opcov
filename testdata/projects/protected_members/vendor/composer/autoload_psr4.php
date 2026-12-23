<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'Symfony\\Component\\Console\\' => array($vendorDir . '/symfony/console'),
    'App\\' => array($baseDir . '/app'),
    'Tests\\' => array($baseDir . '/tests'),
);
