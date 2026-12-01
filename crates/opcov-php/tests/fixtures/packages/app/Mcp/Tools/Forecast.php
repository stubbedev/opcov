<?php

namespace App\Mcp\Tools;

use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Tool;

class Forecast extends Tool
{
    public function handle(Request $request): Response
    {
        return Response::text('rain');
    }
}
