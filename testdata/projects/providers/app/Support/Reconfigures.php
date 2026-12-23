<?php

namespace App\Support;

use App\Providers\AliasingProvider;

final class Reconfigures
{
    public function run(): void
    {
        AliasingProvider::$changed = 'elsewhere';
    }
}
