<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server;

abstract class Tool extends Primitive
{
    public function schema(mixed $schema): array
    {
        return [];
    }

    public function toMethodCall(): array
    {
        return ['name' => $this->name()];
    }

    public function toArray(): array
    {
        return ['name' => $this->name(), 'inputSchema' => $this->schema(null)];
    }
}
