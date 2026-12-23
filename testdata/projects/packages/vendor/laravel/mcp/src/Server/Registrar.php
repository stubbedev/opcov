<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server;

class Registrar
{
    protected array $localServers = [];

    public function web(string $route, string $serverClass): mixed
    {
        return null;
    }

    public function local(string $handle, string $serverClass): void
    {
        $this->localServers[$handle] = $serverClass;
    }
}
