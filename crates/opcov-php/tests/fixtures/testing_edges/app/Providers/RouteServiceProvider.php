<?php

namespace App\Providers;

use App\Http\Controllers\ProfileController;
use Illuminate\Support\Facades\Route;
use Illuminate\Support\ServiceProvider;

class RouteServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Route::get('/booted', [ProfileController::class, 'booted'])->name('booted');
        $this->loadRoutesFrom(base_path('routes/provided.php'));
    }
}
