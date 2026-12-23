<?php

namespace App\Mcp\Resources;

use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Resource;

class Guide extends Resource
{
    public function handle(Request $request): Response
    {
        return Response::text('guide');
    }
}
