<?php

namespace App\Providers;

final class ForwardingModule extends BaseModule
{
    public const BASE = __DIR__ . '/../../modules/forwarding';

    public function boot(): void
    {
        parent::boot();
    }
}
