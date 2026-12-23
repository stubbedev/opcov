<?php

namespace App\Providers;

final class ModuleProvider extends BaseModule
{
    public const BASE = __DIR__ . '/../../modules/billing';

    public const ROUTES = self::BASE . '/routes.php';

    public function boot(): void
    {
        $this->loadRoutesFrom(self::ROUTES);
    }
}
