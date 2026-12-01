<?php

namespace App\Support;

use Illuminate\Support\Facades\Route;

class Routes
{
    public static function register(string $file): void
    {
        Route::group([], $file);
    }
}
