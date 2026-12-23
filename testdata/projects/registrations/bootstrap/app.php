<?php

use App\Exceptions\QuotaExceeded;
use App\Support\QuotaPage;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;

return Application::configure(basePath: dirname(__DIR__))
    ->withProviders()
    ->withExceptions(function (Exceptions $exceptions) {
        $exceptions->render(function (QuotaExceeded $exception) {
            return QuotaPage::show($exception);
        });
    })
    ->create();
