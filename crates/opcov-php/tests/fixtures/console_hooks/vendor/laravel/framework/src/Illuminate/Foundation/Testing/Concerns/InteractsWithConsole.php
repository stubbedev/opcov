<?php

namespace Illuminate\Foundation\Testing\Concerns;

trait InteractsWithConsole
{
    public function artisan($command, $parameters = [])
    {
        return 0;
    }
}
