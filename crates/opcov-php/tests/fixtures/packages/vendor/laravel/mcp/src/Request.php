<?php

declare(strict_types=1);

namespace Laravel\Mcp;

class Request
{
    public function get(string $key, mixed $default = null): mixed
    {
        return $default;
    }
}
