<?php

class ComposerAutoloaderInitFixture
{
    public static function getLoader()
    {
        $loader = new \Composer\Autoload\ClassLoader(\dirname(__DIR__));
        $loader->register(true);

        return $loader;
    }
}
