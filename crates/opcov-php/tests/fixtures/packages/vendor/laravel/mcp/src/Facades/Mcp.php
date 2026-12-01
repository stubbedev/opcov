<?php

declare(strict_types=1);

namespace Laravel\Mcp\Facades;

use Illuminate\Support\Facades\Facade;
use Laravel\Mcp\Server\Registrar;

/**
 * @method static mixed web(string $route, string $serverClass)
 * @method static void local(string $handle, string $serverClass)
 */
class Mcp extends Facade
{
    protected static function getFacadeAccessor(): string
    {
        return Registrar::class;
    }
}
