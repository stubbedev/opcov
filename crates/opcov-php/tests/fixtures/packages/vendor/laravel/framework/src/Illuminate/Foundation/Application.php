<?php

namespace Illuminate\Foundation;

use Illuminate\Contracts\Foundation\Application as ApplicationContract;
use Illuminate\Foundation\Configuration\ApplicationBuilder;

class Application implements ApplicationContract
{
    public function __construct($basePath = null)
    {
    }

    public static function configure(?string $basePath = null)
    {
        return new ApplicationBuilder(new static($basePath));
    }

    public function basePath($path = '')
    {
        return $path;
    }

    public function configPath($path = '')
    {
        return $path;
    }

    public function useConfigPath($path)
    {
        return $this;
    }
}
