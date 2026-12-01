<?php

namespace Illuminate\Contracts\Foundation;

use Illuminate\Contracts\Container\Container;

interface Application extends Container
{
    /**
     * Determine if the application is running in the console.
     *
     * @return bool
     */
    public function runningInConsole();
}
