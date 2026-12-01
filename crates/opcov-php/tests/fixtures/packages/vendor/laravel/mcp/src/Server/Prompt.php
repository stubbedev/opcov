<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server;

abstract class Prompt extends Primitive
{
    public function arguments(): array
    {
        return [];
    }

    public function toMethodCall(): array
    {
        return ['name' => $this->name()];
    }

    public function toArray(): array
    {
        return ['name' => $this->name(), 'arguments' => $this->arguments()];
    }
}
