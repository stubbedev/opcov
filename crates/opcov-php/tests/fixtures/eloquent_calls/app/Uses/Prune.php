<?php

namespace App\Uses;

use Illuminate\Support\Facades\Artisan;

class Prune
{
    public function run(): void
    {
        Artisan::call('model:prune');
    }
}
