<?php

namespace App\Mcp\Tools;

use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Tool;

class CurrentWeather extends Tool
{
    public function handle(Request $request): Response
    {
        return Response::text('sunny');
    }

    public function schema(mixed $schema): array
    {
        return [];
    }

    public function shouldRegister(): bool
    {
        return true;
    }
}
