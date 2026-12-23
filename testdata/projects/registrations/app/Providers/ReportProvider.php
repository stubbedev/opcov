<?php

namespace App\Providers;

use App\Support\ReportManager;
use Illuminate\Support\ServiceProvider;

class ReportProvider extends ServiceProvider
{
    public function boot(): void
    {
        $this->app->make(ReportManager::class)->extend('pdf', function () {
            return null;
        });
    }
}
