<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server;

class ServerContext
{
    public function __construct(
        protected array $tools,
        protected array $resources,
        protected array $prompts,
    ) {
    }
}
