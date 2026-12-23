<?php

declare(strict_types=1);

namespace Laravel\Mcp;

class Response
{
    public static function text(string $text): static
    {
        return new static();
    }
}
