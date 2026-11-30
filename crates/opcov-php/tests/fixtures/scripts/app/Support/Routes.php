<?php

namespace App\Support;

use Illuminate\Support\Facades\Route;

final class Routes
{
    public static function register(string $file): void
    {
        Route::group([], $file);
    }
}
