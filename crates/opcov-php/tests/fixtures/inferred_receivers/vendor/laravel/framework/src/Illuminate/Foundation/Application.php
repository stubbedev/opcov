<?php

namespace Illuminate\Foundation;

class Application
{
    /**
     * @param  string|null  $basePath
     * @return \Illuminate\Foundation\Configuration\ApplicationBuilder
     */
    public static function configure(?string $basePath = null)
    {
        throw new \LogicException();
    }
}
