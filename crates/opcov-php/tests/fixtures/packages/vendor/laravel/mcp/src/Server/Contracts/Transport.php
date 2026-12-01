<?php

declare(strict_types=1);

namespace Laravel\Mcp\Server\Contracts;

use Closure;

interface Transport
{
    public function onReceive(Closure $handler): void;
}
