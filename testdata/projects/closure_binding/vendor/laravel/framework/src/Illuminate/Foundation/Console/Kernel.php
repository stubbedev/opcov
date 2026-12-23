<?php

namespace Illuminate\Foundation\Console;

use Closure;
use Illuminate\Contracts\Console\Kernel as KernelContract;

class Kernel implements KernelContract
{
    /**
     * @param  string  $signature
     * @param  \Closure  $callback
     * @return \Illuminate\Foundation\Console\ClosureCommand
     */
    public function command($signature, Closure $callback)
    {
        return new ClosureCommand($signature, $callback);
    }

    public function call($command, array $parameters = [])
    {
        return 0;
    }
}
