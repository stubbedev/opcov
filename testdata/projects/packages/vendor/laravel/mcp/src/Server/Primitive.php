<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server;

use Illuminate\Contracts\Support\Arrayable;

abstract class Primitive implements Arrayable
{
    protected string $name = '';

    public function name(): string
    {
        return $this->name;
    }

    public function eligibleForRegistration(): bool
    {
        if (method_exists($this, 'shouldRegister')) {
            return $this->shouldRegister();
        }

        return true;
    }

    abstract public function toMethodCall(): array;

    abstract public function toArray(): array;
}
