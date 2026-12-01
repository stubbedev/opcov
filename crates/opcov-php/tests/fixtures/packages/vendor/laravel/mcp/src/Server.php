<?php

declare(strict_types=1);

namespace Laravel\Mcp;

use Laravel\Mcp\Server\Contracts\Transport;
use Laravel\Mcp\Server\ServerContext;

abstract class Server
{
    protected array $tools = [];

    protected array $resources = [];

    protected array $prompts = [];

    public function __construct(
        protected Transport $transport,
    ) {
    }

    public function start(): void
    {
        $this->boot();

        $this->transport->onReceive($this->handle(...));
    }

    protected function boot(): void
    {
    }

    public function handle(string $rawMessage): void
    {
        $this->createContext();
    }

    public function createContext(): ServerContext
    {
        return new ServerContext(tools: $this->tools, resources: $this->resources, prompts: $this->prompts);
    }
}
