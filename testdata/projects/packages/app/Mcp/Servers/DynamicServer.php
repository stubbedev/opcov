<?php

namespace App\Mcp\Servers;

use App\Mcp\Resources\Map;
use App\Mcp\Tools\Radar;
use App\Mcp\Tools\Sonar;
use Laravel\Mcp\Server;

class DynamicServer extends Server
{
    protected function boot(): void
    {
        $this->tools[] = Radar::class;
        $this->resources = array_merge($this->prompts, [Map::class]);
        $this->tools[] = new Sonar();
    }
}
