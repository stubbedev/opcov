<?php

namespace App\Providers;

use App\Services\LocalMailer;
use App\Services\Mailer;
use Illuminate\Support\ServiceProvider;

class LocalMailProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(Mailer::class, LocalMailer::class);
        $this->app->singleton('local.mail', function () {
            return new LocalMailer();
        });
    }
}
