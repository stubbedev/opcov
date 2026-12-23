<?php

namespace App\Providers;

use App\Services\ReplacementService;
use Illuminate\Support\ServiceProvider;

class ReplacementProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('replacement', function () {
            return new ReplacementService();
        });
    }
}
