<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'Illuminate\\' => array($vendorDir . '/laravel/framework/src/Illuminate'),
    'Livewire\\' => array($vendorDir . '/livewire/livewire/src'),
    'App\\' => array($baseDir . '/app'),
);
