<?php

namespace App\Mcp\Servers;

use App\Mcp\Tools\Forecast;
use Laravel\Mcp\Server;

class IdleServer extends Server
{
    protected array $tools = [
        Forecast::class,
    ];

    protected function boot(): void
    {
    }
}
