<?php

use App\Http\Controllers\OrderController;
use App\Http\Controllers\ProfileController;
use App\Http\Controllers\ReportController;
use App\Http\Middleware\Audit;
use Illuminate\Support\Facades\Route;

Route::resource('orders', OrderController::class)->middleware(Audit::class);

Route::get('/reports', ReportController::class)->name('reports')->middleware('reporting');

Route::controller(ProfileController::class)->group(function () {
    Route::get('/profile', 'show')->name('profile.show');
});

Route::prefix('admin')
    ->name('admin.')
    ->group(base_path('routes/admin.php'));
