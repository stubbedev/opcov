<?php

namespace App\Mcp\Prompts;

use Laravel\Mcp\Request;
use Laravel\Mcp\Response;
use Laravel\Mcp\Server\Prompt;

class Describe extends Prompt
{
    public function handle(Request $request): Response
    {
        return Response::text('describe');
    }

    public function arguments(): array
    {
        return [];
    }
}
