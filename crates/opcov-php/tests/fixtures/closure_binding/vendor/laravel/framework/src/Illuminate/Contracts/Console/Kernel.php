<?php

namespace Illuminate\Contracts\Console;

interface Kernel
{
    /**
     * @param  string  $command
     * @param  array  $parameters
     * @return int
     */
    public function call($command, array $parameters = []);
}
