<?php

namespace App\Mcp\Servers;

use App\Mcp\Prompts\Describe;
use App\Mcp\Resources\Guide;
use App\Mcp\Tools\CurrentWeather;
use Laravel\Mcp\Server;

class WeatherServer extends Server
{
    protected array $tools = [
        CurrentWeather::class,
    ];

    protected array $resources = [
        Guide::class,
    ];

    protected array $prompts = [
        Describe::class,
    ];

    protected function boot(): void
    {
    }
}
