<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server;

abstract class Resource extends Primitive
{
    protected string $uri = '';

    public function uri(): string
    {
        return $this->uri;
    }

    public function toMethodCall(): array
    {
        return ['uri' => $this->uri()];
    }

    public function toArray(): array
    {
        return ['uri' => $this->uri()];
    }
}
